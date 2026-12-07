package editor

import (
	"encoding/json"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

type memStore struct {
	values map[string]json.RawMessage
	subs   map[string][]func()
	sets   int
}

func (m *memStore) Raw(k string) json.RawMessage { return m.values[k] }
func (m *memStore) Set(k string, v any) error {
	b, _ := json.Marshal(v)
	if string(m.values[k]) == string(b) {
		return nil
	}
	m.values[k] = b
	m.sets++
	for _, fn := range m.subs[k] {
		fn()
	}
	return nil
}
func (m *memStore) Subscribe(k string, fn func()) func() {
	m.subs[k] = append(m.subs[k], fn)
	return func() {}
}

func TestEditorPreferencesAreReadKeptAndFollowed(t *testing.T) {
	e, _, _, _, _ := newTestEditor(t, ui.Dark)
	s := &memStore{values: map[string]json.RawMessage{
		prefKey: json.RawMessage(`{"wordWrap":true,"indent":2,"fontSize":16,"palette":"forest","toolbarLabels":"text","documentMap":true,"findTransparency":{"enabled":true,"mode":"always","level":40}}`),
	}, subs: map[string][]func(){}}
	e.UsePreferences(s)
	if !e.wrap.Checked || e.indent.Value != "2" || e.view.FontSize != 16 || e.palette.Value != "forest" || !e.labels {
		t.Fatal("preferences not applied")
	}
	if !e.find.trans.enabled || e.find.trans.mode != "always" || e.find.trans.level != 40 {
		t.Fatalf("transparency %+v", e.find.trans)
	}
	if s.sets != 0 {
		t.Fatal("reading wrote the preferences back")
	}
	// A change is kept with every member this window does not set.
	e.syntax.OnChange(false)
	var m map[string]any
	_ = json.Unmarshal(s.values[prefKey], &m)
	if m["syntax"] != false || m["documentMap"] != true || m["fontSize"] != 16.0 {
		t.Fatalf("kept %v", m)
	}
	// Another app's change is followed; bad values are the defaults.
	_ = s.Set(prefKey, map[string]any{"fontSize": 40, "indent": 3, "palette": "neon"})
	if e.view.FontSize != 13 || e.indent.Value != "4" || e.palette.Value != "auto" || e.labels || e.wrap.Checked {
		t.Fatal("defaults not restored")
	}
}

func TestCtrlWheelZoomsTheText(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	openSample(t, e, l)
	u.Layout()
	s := &memStore{values: map[string]json.RawMessage{}, subs: map[string][]func(){}}
	e.UsePreferences(s)
	at := ui.Point{X: e.view.Bounds.X + 100, Y: e.view.Bounds.Y + 50}
	u.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: at, Wheel: 1, Mods: ui.ModCtrl})
	if e.view.FontSize != 14 || e.fontSize.Value != "14" {
		t.Fatalf("zoom: %v %q", e.view.FontSize, e.fontSize.Value)
	}
	for i := 0; i < 20; i++ {
		u.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: at, Wheel: -1, Mods: ui.ModCtrl})
	}
	if e.view.FontSize != 10 || string(s.values[prefKey]) == "" {
		t.Fatal("zoom out did not stop at 10 or was not kept")
	}
}

func TestEmptyEditorTabAndCustomPalette(t *testing.T) {
	e, u, _, _, _ := newTestEditor(t, ui.Dark)
	size := ui.Size{W: 640, H: 400}
	u.Resize(size)
	if e.tabs.Hidden || e.buttons["find"].Disabled || e.message.Text != "Ready to open a document." {
		t.Fatal("empty editor must show the New document tab and Find action")
	}
	e.buttons["split"].OnClick()
	if !e.split || e.grid.Hidden {
		t.Fatal("empty split panes are not visible")
	}
	e.toggleSplit()
	store := &memStore{values: map[string]json.RawMessage{}, subs: map[string][]func(){}}
	e.UsePreferences(store)
	e.palette.OnChange("custom")
	u.Layout()
	if e.colorPanel.Hidden || len(e.colorInputs) != 7 {
		t.Fatal("selecting Custom did not open all seven color roles")
	}
	if e.colorPanel.Bounds.H <= 0 || e.empty.Bounds.H < 45 || e.colorPanel.Bounds.Bottom() > e.body.Bounds.Y {
		t.Fatalf("custom colors must leave the document workspace visible: palette=%+v workspace=%+v", e.colorPanel.Bounds, e.empty.Bounds)
	}
	nativeuitest.Render(t, u, size, "editor-compact-custom-palette")
	// The roles below the viewport remain reachable using the inline scrollbar.
	last := e.colorInputs["property"].hex
	before := last.Bounds.Bottom()
	u.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: ui.Point{X: e.colorPanel.Bounds.Right() - 5, Y: e.colorPanel.Bounds.Y + 25}, Wheel: -3})
	if before <= e.colorPanel.Bounds.Bottom() || last.Bounds.Bottom() > e.colorPanel.Bounds.Bottom() || e.colorPanel.Offset == 0 {
		t.Fatal("palette scroll did not expose the final color role")
	}
	e.setCustomColor("keyword", "bad")
	if !e.colorInputs["keyword"].hex.Invalid || e.customColors["keyword"] != "" {
		t.Fatal("invalid input changed the saved color")
	}
	e.setCustomColor("keyword", "#3366AA")
	e.toggleColorPanel()
	reopened, _, _, _, _ := newTestEditor(t, ui.Light)
	reopened.UsePreferences(store)
	if e.palette.Value != "custom" || reopened.customColors["keyword"] != "#3366aa" || reopened.colorInputs["keyword"].hex.Value != "#3366aa" {
		t.Fatal("custom color did not survive reopening the editor")
	}
}
