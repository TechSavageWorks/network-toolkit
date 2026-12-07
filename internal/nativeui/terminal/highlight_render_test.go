package terminal

import (
	"os"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
	"networktoolkit/internal/nativeui/term"
)

type highlightPaint struct {
	text  string
	color ui.Color
}

type highlightCanvas struct {
	nullCanvas
	runs []highlightPaint
}

func (c *highlightCanvas) Text(_ ui.Font, color ui.Color, _, _ float64, text string) {
	c.runs = append(c.runs, highlightPaint{strings.TrimSpace(text), color})
}

func (c *highlightCanvas) has(text string, color ui.Color) bool {
	for _, run := range c.runs {
		if run.text == text && run.color == color {
			return true
		}
	}
	return false
}

// Render the same fictional configuration as the Classic browser fixture.
// NTK_PREVIEW writes actual native-widget SVG output on Linux, or GDI PNGs
// through the existing Windows preview host. No device or engine is contacted.
func TestUniversalConfigurationRender(t *testing.T) {
	data, err := os.ReadFile("../../../scripts/fixtures/terminal-universal-config.txt")
	if err != nil {
		t.Fatal(err)
	}
	plain := strings.TrimRight(string(data), "\r\n")
	for _, theme := range []ui.Theme{ui.Dark, ui.Light} {
		t.Run(theme.Name, func(t *testing.T) {
			w, u := testWorkspace(t)
			u.SetTheme(theme)
			u.Resize(ui.Size{W: 1440, H: 1000})
			_ = w.store().Set("terminalFontSize", 15)
			_ = w.store().Set("terminalAppearance", map[string]any{"highlightUnderlines": false})
			u.Layout()
			w.apply(&Batch{Sessions: []SessionInfo{{ID: "universal", Type: "ssh", Label: "Lab access switch", Host: "192.0.2.10", Port: 22, State: "connected"}}})
			u.Layout()
			v := w.current().view
			// Ordinary configuration output uses the terminal foreground in
			// both themes. Explicit device attributes are checked separately.
			v.Write(w.x, []byte(strings.ReplaceAll(plain, "\n", "\r\n")))
			x, y := v.Emu.Cursor()
			nativeuitest.Render(t, u, ui.Size{W: 1440, H: 1000}, "terminal-universal-native-"+theme.Name)
			canvas := &highlightCanvas{}
			v.Paint(w.x, canvas)
			for text, kind := range map[string]string{"spanning-tree": "command", "power-over-ethernet": "command", "bpdu-guard": "field", "port-type": "field", "allocate-by": "field", "admin-edge": "value", "class": "value", "10,20,30": "number", "LAB-EDGE-ACCESS": "comment"} {
				if !canvas.has(text, v.Coloring.Colors[kind]) {
					t.Errorf("%q was not painted with its %s color", text, kind)
				}
			}
			if v.Text() != plain+"\n" {
				t.Fatal("highlighting changed retained text")
			}
			v.SelectAll()
			if strings.TrimRight(v.SelectionText(), "\n") != plain {
				t.Fatal("highlighting changed copied text")
			}
			v.ClearSelection()
			if cx, cy := v.Emu.Cursor(); cx != x || cy != y {
				t.Fatal("highlighting moved the cursor")
			}
			w.setMember("terminalAppearance", "highlightColors", map[string]string{"command": "#12AB34", "field": "#D67821"})
			canvas.runs = nil
			v.Paint(w.x, canvas)
			if !canvas.has("spanning-tree", ui.Hex("#12AB34")) || !canvas.has("bpdu-guard", ui.Hex("#D67821")) {
				t.Fatal("native renderer did not retain custom role colors")
			}
		})
	}
}

func TestUniversalConfigurationPreservesRemoteAttributes(t *testing.T) {
	w, _ := testWorkspace(t)
	v := NewView(w.look(), term.Options{})
	v.SetColoring(w.coloring("ssh", v.Look()))
	v.Layout(w.x, ui.Rect{W: 900, H: 300})
	line := "spanning-tree bpdu-guard"
	v.Write(w.x, []byte("\x1b[37m"+line+"\x1b[0m\r\n\x1b[31m"+line+"\x1b[0m\r\n\x1b[7m"+line+"\x1b[0m\r\n\x1b[8m"+line+"\x1b[0m"))
	before := v.Text()
	for row := 0; row < 3; row++ {
		marks := v.marks(row)
		if len(marks) != 2 {
			t.Fatalf("row %d lacks complete command/option marks: %v", row, marks)
		}
		for _, mark := range marks {
			if mark.colorable != (row == 0) {
				t.Fatalf("row %d changed remote ANSI eligibility", row)
			}
		}
	}
	if len(v.marks(3)) != 0 {
		t.Fatal("hidden remote text received visible marks")
	}
	canvas := &highlightCanvas{}
	v.Paint(w.x, canvas)
	if !canvas.has(line, v.col.ansi[1]) {
		t.Fatal("remote red text was recolored")
	}
	if v.Text() != before {
		t.Fatal("painting changed terminal data")
	}
	if color, ok := v.Emu.ScreenLine(0).Cells[0].Attr.FG.Index(); !ok || color != 7 {
		t.Fatal("semantic color rewrote the neutral ANSI cell")
	}
}
