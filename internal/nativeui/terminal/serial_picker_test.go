package terminal

import (
	"io"
	"net/http"
	"net/http/httptest"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"testing"
	"time"
)

func TestSerialPickerDiscovery(t *testing.T) {
	for _, tc := range []struct {
		name, ports, saved, edit, want string
		count                          int
	}{
		{"zero", "[]", "", "", "", 0},
		{"one", `[{"name":"COM5","description":"Fixture adapter"}]`, "", "", "COM5", 1},
		{"many", `[{"name":"COM5"},{"name":"COM7"}]`, "", "", "", 2},
		{"missing saved", `[{"name":"COM5"}]`, "COM9", "", "COM9", 1},
		{"refresh while editing", `[{"name":"COM5"}]`, "", "COM11", "COM11", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, u := testWorkspace(t)
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/terminals/serial-ports" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				io.WriteString(rw, `{"ports":`+tc.ports+`}`)
			}))
			defer srv.Close()
			w.api.E = engine.New(srv.URL, "fixture")
			queue := make(chan func(), 4)
			w.shell.SetPost(func(fn func()) { queue <- fn })
			f := &connectForm{w: w, draft: Config{Type: "serial", SerialPort: tc.saved}}
			w.cform = f
			field := ui.NewTextField("", nil)
			field.SetValue(tc.saved)
			area := f.serialPorts(field).(*ui.Box)
			row := area.Children[0].(*ui.Box)
			if row.Children[0] != field {
				t.Fatal("port field is not the dropdown")
			}
			pump := func() {
				select {
				case fn := <-queue:
					fn()
				case <-time.After(5 * time.Second):
					t.Fatal("no discovery reply")
				}
			}
			if tc.edit != "" {
				row.Children[1].(*ui.Button).OnClick()
				field.SetValue(tc.edit)
				field.OnChange(tc.edit)
				pump()
			}
			pump()
			if field.Value != tc.want || f.draft.SerialPort != tc.want || len(field.Choices) != tc.count {
				t.Fatalf("field %q draft %q options %+v", field.Value, f.draft.SerialPort, field.Choices)
			}
			if tc.name == "one" && field.Choices[0].Text != "Fixture adapter (COM5)" {
				t.Fatal(field.Choices)
			}
			if tc.name == "many" {
				field.Event(w.x, &ui.Event{Kind: ui.KeyDown, Key: ui.KeyArrowDown})
				u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnd})
				u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
				if f.draft.SerialPort != "COM7" || field.Value != "COM7" {
					t.Fatal("port selection failed")
				}
			}
		})
	}
}
