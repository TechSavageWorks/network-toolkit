package diag

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

var diskFreeSpace = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

func availableDownloadSpace(dir string) (uint64, error) {
	clean := filepath.Clean(dir)
	if clean[len(clean)-1] != '\\' {
		clean += "\\"
	}
	path, err := syscall.UTF16PtrFromString(clean)
	if err != nil {
		return 0, err
	}
	var available uint64
	ok, _, err := diskFreeSpace.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&available)), 0, 0)
	if ok == 0 {
		return 0, err
	}
	return available, nil
}
