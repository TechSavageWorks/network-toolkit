//go:build windows

package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

// Ask Shell to select the exact filesystem item. No command-line parsing (in
// particular, no comma/space ambiguity) and no invocation of the item itself.
func updateRevealPath(path string) error {
	wide, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := syscall.NewLazyDLL("ole32.dll")
	shell := syscall.NewLazyDLL("shell32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 6) // apartment threaded, no OLE1 DDE
	if int32(hr) < 0 {
		return fmt.Errorf("Windows Shell initialization failed (0x%08x)", uint32(hr))
	}
	defer ole.NewProc("CoUninitialize").Call()
	var item uintptr
	hr, _, _ = shell.NewProc("SHParseDisplayName").Call(uintptr(unsafe.Pointer(wide)), 0, uintptr(unsafe.Pointer(&item)), 0, 0)
	if int32(hr) < 0 || item == 0 {
		return fmt.Errorf("Windows could not resolve the preserved file (0x%08x)", uint32(hr))
	}
	defer ole.NewProc("CoTaskMemFree").Call(item)
	parentName, err := syscall.UTF16PtrFromString(filepath.Dir(path))
	if err != nil {
		return err
	}
	var parent uintptr
	hr, _, _ = shell.NewProc("SHParseDisplayName").Call(uintptr(unsafe.Pointer(parentName)), 0, uintptr(unsafe.Pointer(&parent)), 0, 0)
	if int32(hr) < 0 || parent == 0 {
		return fmt.Errorf("Windows could not resolve the containing folder (0x%08x)", uint32(hr))
	}
	defer ole.NewProc("CoTaskMemFree").Call(parent)
	child, _, _ := shell.NewProc("ILFindLastID").Call(item)
	if child == 0 {
		return fmt.Errorf("Windows could not resolve the preserved item")
	}
	// Supply the folder and its one relative child explicitly, including when
	// Explorer is opening the folder for the first time.
	hr, _, _ = shell.NewProc("SHOpenFolderAndSelectItems").Call(parent, 1, uintptr(unsafe.Pointer(&child)), 0)
	if int32(hr) < 0 {
		return fmt.Errorf("Windows could not select the preserved file (0x%08x)", uint32(hr))
	}
	return updateSelectRevealedItem(parent, child)
}
