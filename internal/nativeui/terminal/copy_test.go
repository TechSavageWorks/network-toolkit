package terminal

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
	"networktoolkit/internal/nativeui/term"
)

func copyFixture(theme ui.Theme, host ui.Host) (*View, *ui.UI) {
	v := NewView(DefaultLook(theme.Name), term.Options{Scrollback: 20})
	v.CopyOnClick = true
	color := ui.Hex("#4488ff")
	v.SetColoring(Coloring{On: true, Underlines: true, Colors: map[string]ui.Color{
		"address": color, "mac": color, "interface": color, "warning": color, "error": color, "success": color,
	}})
	u := ui.NewUI(theme, host, v)
	u.Resize(ui.Size{W: 760, H: 260})
	return v, u
}

func copyPoint(v *View, row, col int) ui.Point {
	return ui.Point{X: v.inner.X + (float64(col)+.25)*v.cellW, Y: v.inner.Y + (float64(row)+.5)*v.cellH}
}

type hoverCanvas struct {
	nullCanvas
	row   ui.Rect
	color ui.Color
	found bool
}

func (h *hoverCanvas) FillRect(r ui.Rect, c ui.Color) {
	if r == h.row && c == h.color {
		h.found = true
	}
}

func TestClassicTerminalRowHoverInBothThemes(t *testing.T) {
	for _, theme := range []ui.Theme{ui.Dark, ui.Light} {
		t.Run(theme.Name, func(t *testing.T) {
			v, u := copyFixture(theme, nativeuitest.NewHost())
			v.Write(&u.Ctx, []byte("one\r\ntwo"))
			p := copyPoint(v, 1, 1)
			u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: p})
			cols, _ := v.Emu.Size()
			c := &hoverCanvas{row: ui.Rect{X: v.inner.X, Y: v.inner.Y + v.cellH, W: float64(cols) * v.cellW, H: v.cellH}, color: theme.Accent.WithAlpha(.08)}
			v.Paint(&u.Ctx, c)
			if !c.found {
				t.Fatal("native console did not paint the hovered row")
			}
			u.Dispatch(&ui.Event{Kind: ui.MouseLeave})
			c.found = false
			v.Paint(&u.Ctx, c)
			if c.found {
				t.Fatal("row tint survived pointer leave")
			}
			u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: p})
			v.CopyOnClick = false
			v.Paint(&u.Ctx, c)
			if c.found {
				t.Fatal("row tint ignored the setting")
			}
		})
	}
}

func TestClassicTerminalValueClickIsLocalAndPreservesSelection(t *testing.T) {
	h := nativeuitest.NewHost()
	v, u := copyFixture(ui.Dark, h)
	var sent strings.Builder
	v.OnInput = func(s, origin string) { sent.WriteString(s) }
	v.OnCopyValue = func(s, label string) { h.SetClipboardText(s) }
	v.Write(&u.Ctx, []byte("IP 192.0.2.8/24  IPv6 2001:db8::2/64  MAC 00:11:22:33:44:55\r\n"))
	v.Emu.FocusEvents = true
	v.SelectAll()
	old := v.SelectionText()
	for _, tc := range []struct {
		col  int
		want string
	}{{4, "192.0.2.8/24"}, {22, "2001:db8::2/64"}, {43, "00:11:22:33:44:55"}} {
		p := copyPoint(v, 0, tc.col)
		u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
		u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
		got, _ := h.ClipboardText()
		if got != tc.want {
			t.Fatalf("clicked at column %d: copied %q, want %q", tc.col, got, tc.want)
		}
	}
	if sent.Len() != 0 || u.Focus() != nil || v.SelectionText() != old {
		t.Fatalf("copy click sent input %q, changed focus, or disrupted selection", sent.String())
	}
}

func TestClassicTerminalValueClickRejectsDragMouseModeAndStaleContent(t *testing.T) {
	v, u := copyFixture(ui.Dark, nativeuitest.NewHost())
	copied := 0
	v.OnCopyValue = func(s, label string) { copied++ }
	v.OnInput = func(s, origin string) {}
	put := func(s string) { v.Write(&u.Ctx, []byte("\r\x1b[2K"+s)) }
	put("IP 192.0.2.8/24")
	p := copyPoint(v, 0, 5)
	down := func() { u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p}) }
	up := func(at ui.Point) { u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: at}) }

	down()
	put("IP 192.0.2.9/24")
	up(p)
	if copied != 0 {
		t.Fatal("copied changed output")
	}

	down()
	to := copyPoint(v, 0, 12)
	u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: to})
	up(to)
	if copied != 0 || !v.HasSelection() {
		t.Fatal("dragging did not stay an ordinary selection")
	}

	v.Emu.Mouse = term.MouseAny
	down()
	up(p)
	if copied != 0 {
		t.Fatal("copied while a remote program owns the mouse")
	}
	v.Emu.Mouse = term.MouseOff

	put("IP \x1b[8m192.0.2.8/24\x1b[0m")
	if hit := v.valueAt(p); hit.text != "" || strings.Contains(v.copyLine(v.top).text, "192.0.2.8") {
		t.Fatal("hidden terminal output was exposed to copy")
	}
	put("IP 192.0.2.8/24")
	v.CopyOnClick = false
	down()
	up(p)
	if copied != 0 {
		t.Fatal("copied while click-to-copy was disabled")
	}
}

func TestClassicTerminalCopyFeedbackStaysInCopyingPaneAndExpires(t *testing.T) {
	h := nativeuitest.NewHost()
	h.Timers = true
	v, u := copyFixture(ui.Dark, h)
	w := &Workspace{x: &u.Ctx}
	other := NewView(DefaultLook("dark"), term.Options{})
	w.copyConsoleValue(v, "192.0.2.8/24", "IP / CIDR")
	if v.copyFeedback != "IP / CIDR copied" || other.copyFeedback != "" {
		t.Fatal("successful copy must show confirmation only in the copying pane")
	}
	var c nullCanvas
	v.Paint(&u.Ctx, &c)
	if !strings.Contains(strings.Join(c.texts, "\n"), "IP / CIDR copied") {
		t.Fatal("confirmation was not drawn")
	}
	h.Fire()
	if v.copyFeedback != "" {
		t.Fatal("copy confirmation did not expire")
	}
}

func TestCopyHintTracksValuesWithinOneRow(t *testing.T) {
	for _, theme := range []ui.Theme{ui.Light, ui.Dark} {
		v, u := copyFixture(theme, nativeuitest.NewHost())
		v.OnCopyValue = func(string, string) {}
		v.Write(&u.Ctx, []byte("IP 192.0.2.8/24  IPv6 2001:db8::2/64"))
		for _, tc := range []struct {
			col  int
			want bool
		}{{0, false}, {4, true}, {16, false}, {23, true}} {
			u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: copyPoint(v, 0, tc.col)})
			var c nullCanvas
			v.Paint(&u.Ctx, &c)
			if got := v.Cursor == ui.CursorArrow; got != tc.want {
				t.Fatalf("%s column %d: actionable cursor = %v", theme.Name, tc.col, got)
			}
			if got := strings.Contains(strings.Join(c.texts, "\n"), "Copy"); got != tc.want {
				t.Fatalf("%s column %d: hint visible = %v", theme.Name, tc.col, got)
			}
		}
	}
}

func TestClickCopiesNetworkIdentitiesExactly(t *testing.T) {
	v, u := copyFixture(ui.Dark, nativeuitest.NewHost())
	var got, label string
	v.OnCopyValue = func(s, role string) { got, label = s, role }
	lldpHeader := "LocalPort | ChassisId      PortId PortDescr SysName"
	lldpRow := "A3          001122-aabbcc  22     22        LAB CABINET 2"
	vlanHeader := "VLAN Name               Status    Ports"
	vlanRow := "10   Staff Wireless     active    Eth1"
	rows := []string{lldpHeader, "----------+-------------------------------------------", lldpRow, "", vlanHeader, vlanRow,
		"Lab-Access-01(config)# show vlan", "System Name: \x1b[8mNOT COPIED\x1b[0m"}
	v.Write(&u.Ctx, []byte(strings.Join(rows, "\r\n")))
	for _, tc := range []struct {
		row         int
		text, label string
	}{
		{2, "001122-aabbcc", "MAC address"}, {2, "LAB CABINET 2", "System name"}, {5, "Staff Wireless", "VLAN name"},
		{6, "Lab-Access-01", "Hostname"},
	} {
		col := strings.Index(rows[tc.row], tc.text)
		p := copyPoint(v, tc.row, col+1)
		u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
		u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
		if got != tc.text || label != tc.label {
			t.Errorf("row %d copied %q (%s); want %q (%s)", tc.row, got, label, tc.text, tc.label)
		}
	}
	for _, p := range []ui.Point{copyPoint(v, 5, strings.Index(vlanRow, "active")), copyPoint(v, 6, 21), copyPoint(v, 7, 17)} {
		if hit := v.valueAt(p); hit.label == "VLAN name" || hit.label == "System name" || hit.label == "Hostname" {
			t.Errorf("unrelated or hidden cell got identity %q (%s)", hit.text, hit.label)
		}
	}
}

func TestPortCopyInNativeTerminal(t *testing.T) {
	v, u := copyFixture(ui.Dark, nativeuitest.NewHost())
	var got, label string
	v.OnCopyValue = func(s, role string) { got, label = s, role }
	rows := []string{
		"LocalPort | ChassisId      PortId PortDescr SysName",
		"----------+-------------------------------------------",
		"A3          001122-aabbcc  22     99        LAB SW",
		"",
		"Interface               Status    VLAN",
		"xe-0/0/0:0               up        42",
		"",
		"Source Port: 49152  Destination Port: 443",
		"Remote Interface = X0",
		"Port: \x1b[8mA9\x1b[0m",
		"Firmware build 12345",
	}
	v.Write(&u.Ctx, []byte(strings.Join(rows, "\r\n")))
	for _, tc := range []struct {
		row   int
		value string
	}{{2, "A3"}, {2, "22"}, {5, "xe-0/0/0:0"}, {7, "49152"}, {7, "443"}, {8, "X0"}} {
		col := strings.Index(rows[tc.row], tc.value)
		if tc.row == 2 && tc.value == "22" {
			col = strings.Index(rows[tc.row], "  22") + 2 // skip the coincidental digits in the MAC
		}
		p := copyPoint(v, tc.row, col)
		got, label = "", ""
		u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
		u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
		if got != tc.value || label != "Port" {
			t.Errorf("row %d copied %q (%s), want %q (Port)", tc.row, got, label, tc.value)
		}
	}
	for _, p := range []ui.Point{copyPoint(v, 2, strings.Index(rows[2], "99")), copyPoint(v, 5, strings.Index(rows[5], "42")), copyPoint(v, 9, 6), copyPoint(v, 10, strings.Index(rows[10], "12345"))} {
		if hit := v.valueAt(p); hit.label == "Port" {
			t.Errorf("unexpected port %q", hit.text)
		}
	}
}

func TestVLANColumnAndIDCopyInNativeTerminal(t *testing.T) {
	v, u := copyFixture(ui.Dark, nativeuitest.NewHost())
	var got, label string
	v.OnCopyValue = func(s, role string) { got, label = s, role }
	rows := []string{"VLAN", "------------------", "DEFAULT_VLAN", "Storage - Lab", "",
		"VLAN Name               Status    Ports", "20   Staff Wireless     active    Eth1", "",
		"VLAN ID: 100", "VLAN ID: 4095", "VLAN: \x1b[8mHidden Staff\x1b[0m"}
	v.Write(&u.Ctx, []byte(strings.Join(rows, "\r\n")))
	for _, tc := range []struct {
		row         int
		value, role string
	}{{2, "DEFAULT_VLAN", "VLAN name"}, {3, "Storage - Lab", "VLAN name"}, {6, "20", "VLAN ID"}, {6, "Staff Wireless", "VLAN name"}, {8, "100", "VLAN ID"}} {
		got, label = "", ""
		p := copyPoint(v, tc.row, strings.Index(rows[tc.row], tc.value))
		u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
		u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
		if got != tc.value || label != tc.role {
			t.Errorf("row %d copied %q (%s), want %q (%s)", tc.row, got, label, tc.value, tc.role)
		}
	}
	for _, p := range []ui.Point{copyPoint(v, 9, 9), copyPoint(v, 10, 6)} {
		if hit := v.valueAt(p); hit.label == "VLAN name" || hit.label == "VLAN ID" {
			t.Errorf("invalid/hidden VLAN copied %q", hit.text)
		}
	}
}
