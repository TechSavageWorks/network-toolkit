package tools

import (
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/platform"
	"runtime"
	"syscall"
)

var folderOwner = syscall.NewLazyDLL("user32.dll").NewProc("GetActiveWindow")

func chooseShareFolder(s *app.Shell, done func(string, error)) {
	owner, _, _ := folderOwner.Call()
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		path, err := platform.ChooseShareFolder(owner)
		s.Post(func() { done(path, err) })
	}()
}

func serverDiskShares(server string) ([]string, error) { return platform.DiskShares(server) }

func networkComputers() ([]string, error) { return platform.NetworkComputers() }
