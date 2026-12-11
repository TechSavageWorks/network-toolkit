package platform

import (
	"errors"
	"path/filepath"

	"syscall"
	"unsafe"
)

var (
	folderOLE       = syscall.NewLazyDLL(filepath.Join(systemDir, "ole32.dll"))
	initFolderOLE   = folderOLE.NewProc("OleInitialize")
	uninitFolderOLE = folderOLE.NewProc("OleUninitialize")
	freeFolderItem  = folderOLE.NewProc("CoTaskMemFree")

	folderShell  = syscall.NewLazyDLL(filepath.Join(systemDir, "shell32.dll"))
	browseFolder = folderShell.NewProc("SHBrowseForFolderW")
	folderPath   = folderShell.NewProc("SHGetPathFromIDListEx")
	mappedShare  = syscall.NewLazyDLL(filepath.Join(systemDir, "mpr.dll")).NewProc("WNetGetConnectionW")
)

// Mirrors BROWSEINFOW, including its pointer-sized callback and data fields.
type folderBrowseInfo struct {
	owner, root    uintptr
	display, title *uint16
	flags          uint32
	callback, data uintptr
	image          int32
}

// ChooseShareFolder opens the Windows folder picker on a locked OS thread supplied by the caller.
func ChooseShareFolder(owner uintptr) (string, error) {
	if hr, _, _ := initFolderOLE.Call(0); int32(hr) < 0 {
		return "", errors.New("Windows could not open the folder browser.")
	}
	defer uninitFolderOLE.Call()
	title, _ := syscall.UTF16PtrFromString("Choose a shared folder for the write test")
	var display [syscall.MAX_PATH]uint16
	const returnFolders = 0x1
	const newUI = 0x50
	const noNewFolder = 0x200
	info := folderBrowseInfo{owner: owner, display: &display[0], title: title, flags: returnFolders | newUI | noNewFolder}
	item, _, _ := browseFolder.Call(uintptr(unsafe.Pointer(&info)))
	if item == 0 {
		return "", nil
	}
	defer freeFolderItem.Call(item)
	buf := make([]uint16, 32768)
	ok, _, _ := folderPath.Call(item, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	if ok == 0 {
		return "", errors.New("Select a shared folder inside the network computer.")
	}
	path := syscall.UTF16ToString(buf)
	drive := filepath.VolumeName(path)
	if len(drive) == 2 && drive[1] == ':' {
		letter, _ := syscall.UTF16PtrFromString(drive)
		size := uint32(len(buf))
		status, _, _ := mappedShare.Call(uintptr(unsafe.Pointer(letter)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if status != 0 {
			return "", errors.New("Choose a network share or a mapped network drive.")
		}
		path = filepath.Join(syscall.UTF16ToString(buf), path[len(drive):])
	}
	return path, nil
}
