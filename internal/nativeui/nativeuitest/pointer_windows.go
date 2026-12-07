//go:build windows

package nativeuitest

import (
	"os"
	"syscall"
)

// ShowHostedPointer normalizes the hosted VM's per-UI-thread visibility count.
// Call and restore on that same UI thread. It never supplies a cursor image:
// Windows/OLE still selects the actual Copy/no-drop cursor being observed.
func ShowHostedPointer() func() {
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		return func() {}
	}
	show := syscall.NewLazyDLL("user32.dll").NewProc("ShowCursor")
	count := 0
	for count < 8 {
		value, _, _ := show.Call(1)
		count++
		if int32(value) >= 0 {
			break
		}
	}
	return func() {
		for count > 0 {
			show.Call(0)
			count--
		}
	}
}
