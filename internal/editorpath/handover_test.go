package editorpath

import (
	"strings"
	"testing"
)

func TestWindowsHandoverRejectsUNCAndMappedDrives(t *testing.T) {
	lookups := 0
	mapped := func(path string) bool {
		lookups++
		return strings.HasPrefix(path, "Z:")
	}
	for _, test := range []struct {
		path string
		ok   bool
	}{
		{"//server/share/unsaved.cfg", false},
		{"\\\\server\\share\\unsaved.cfg", false},
		{"Z:\\mapped\\unsaved.cfg", false},
		{"C:\\local\\kept.cfg", true},
	} {
		if got := checkHandover(test.path, true, mapped) == nil; got != test.ok {
			t.Errorf("eligible(%q) = %t, want %t", test.path, got, test.ok)
		}
	}
	if lookups != 2 {
		t.Fatalf("expected only drive-letter paths to query drive type, got %d", lookups)
	}
}
