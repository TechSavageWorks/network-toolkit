//go:build windows

package desktop

import (
	"context"
	"os"
	"testing"
	"time"
	"unsafe"
)

func TestWindowsStartupSplashNamesRendererAndCloses(t *testing.T) {
	if os.Getenv("NETWORK_TOOLKIT_NATIVE_MAIN_TEST") != "1" {
		t.Skip("set NETWORK_TOOLKIT_NATIVE_MAIN_TEST=1 on an interactive Windows runner")
	}
	find := wndUser32.NewProc("FindWindowW")
	for _, c := range []struct {
		mode   StartupInterface
		title  string
		cancel bool
	}{
		{StartupNative, "Toolkit splash fixture - Starting Native mode...", false},
		{StartupClassic, "Toolkit splash fixture - Starting Classic mode...", true},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		finish := StartLoadingSplash(ctx, Config{Title: "Toolkit splash fixture", DataDir: t.TempDir(), Stop: cancel}, c.mode)
		defer finish()
		title := utf16String(c.title)
		handle, _, _ := find.Call(0, uintptr(unsafe.Pointer(title)))
		if handle == 0 {
			t.Fatalf("could not find splash named %q", c.title)
		}
		if visible, _, _ := wndIsWindowVisible.Call(handle); visible == 0 {
			t.Fatalf("splash named %q is not visible", c.title)
		}
		if c.cancel {
			wndPostMessage.Call(handle, wmClose, 0, 0)
			select {
			case <-ctx.Done():
			case <-time.After(3 * time.Second):
				t.Fatal("cancelling the splash did not stop startup")
			}
		}
		finish()
		if visible, _, _ := wndIsWindowVisible.Call(handle); visible != 0 {
			t.Fatalf("splash %q is still visible after finish", c.title)
		}
		if !c.cancel && ctx.Err() != nil {
			t.Fatal("programmatic splash completion cancelled the app")
		}
	}
}
