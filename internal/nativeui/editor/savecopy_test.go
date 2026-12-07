package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func TestNativeEditorMoreSavesCopyWithoutAdoptingIt(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	d := e.active
	path, uid, lease := d.Path, d.UID, d.Lease
	d.afterSave = func() { t.Error("Save copy invoked the normal save callback") }
	typeText(u, "a\nb")
	d.Format = Format{Encoding: "UTF-16LE", BOM: true, EOL: "CRLF"}
	dest := filepath.Join(t.TempDir(), "copy.txt")
	e.pickCopy = func(suggest string) (string, error) {
		if suggest != "Untitled - Copy.txt" {
			t.Errorf("suggested copy name: %q", suggest)
		}
		return dest, nil
	}
	u.Layout()
	e.buttons["more"].OnClick()
	if len(u.Overlays()) != 1 {
		t.Fatal("More did not open")
	}
	menu := u.Overlays()[0].Widget.(*ui.Menu)
	if menu.Items[0].Text != "Save copy" || menu.Items[0].Disabled {
		t.Fatalf("first More item is %q (disabled %v)", menu.Items[0].Text, menu.Items[0].Disabled)
	}
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyHome})
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
	l.pump(t, func() bool { return !d.Busy() })
	raw, err := os.ReadFile(dest)
	want := []byte{0xff, 0xfe, 'a', 0, '\r', 0, '\n', 0, 'b', 0}
	if err != nil || !bytes.Equal(raw, want) {
		t.Fatalf("copy bytes %x: %v (status: %s)", raw, err, e.message.Text)
	}
	if d != e.active || d.Path != path || d.UID != uid || d.Lease != lease || !d.Untitled || !d.Dirty() || !d.Meta.CanUndo {
		t.Fatal("Save copy changed the open draft or its ownership, dirty status or history")
	}
}
