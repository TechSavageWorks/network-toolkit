//go:build windows

package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

// Shell can report S_OK for open-and-select while opening an unselected folder.
// Finish through that exact folder's view, without invoking the file, changing
// another folder, starting PowerShell, or depending on command-line quoting.
// Interfaces/slots match Microsoft's ExDisp.h and ShObjIdl_core.h.
func updateSelectRevealedItem(parent, child uintptr) error {
	class := updateShellGUID("9BA05972-F6A8-11CF-A442-00A0C90A8F39") // ShellWindows
	iid := updateShellGUID("85CB6900-4D95-11CF-960C-0080C7F4EE85")
	var collection uintptr
	hr, _, _ := syscall.NewLazyDLL("ole32.dll").NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&class)), 0, 4, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&collection)))
	if int32(hr) < 0 || collection == 0 {
		return fmt.Errorf("Windows could not find the opened folder (0x%08x)", uint32(hr))
	}
	defer updateShellCall(collection, 2)
	deadline := time.Now().Add(5 * time.Second)
	confirmed := 0
	for {
		selected := false
		var count int32
		if int32(updateShellCall(collection, 7, uintptr(unsafe.Pointer(&count)))) >= 0 {
			for index := int32(0); index < count; index++ {
				// IShellWindows.Item takes VARIANT by value: indirect on Win64,
				// four stack words on Win32. VT_I4 contains only the window index.
				variant := [3]uint64{3, uint64(index), 0}
				var window uintptr
				if unsafe.Sizeof(uintptr(0)) == 8 {
					hr = updateShellCall(collection, 8, uintptr(unsafe.Pointer(&variant)), uintptr(unsafe.Pointer(&window)))
				} else {
					hr = updateShellCall(collection, 8, 3, 0, uintptr(index), 0, uintptr(unsafe.Pointer(&window)))
				}
				if int32(hr) >= 0 && window != 0 {
					exact, err := updateSelectInShellWindow(window, parent, child)
					updateShellCall(window, 2)
					if err != nil {
						return err
					}
					if exact {
						selected = true
						break
					}
				}
			}
		}
		if selected {
			confirmed++
			if confirmed == 2 {
				return nil
			}
		} else {
			confirmed = 0
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("The folder opened, but Windows could not select the preserved file")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func updateSelectInShellWindow(window, parent, child uintptr) (bool, error) {
	provider := updateShellQuery(window, "6D5140C1-7436-11CE-8034-00AA006009FA") // IServiceProvider
	if provider == 0 {
		return false, nil
	}
	defer updateShellCall(provider, 2)
	service := updateShellGUID("4C96BE40-915C-11CF-99D3-00AA004AE837") // STopLevelBrowser
	iid := updateShellGUID("000214E2-0000-0000-C000-000000000046")     // IShellBrowser
	var browser uintptr
	if int32(updateShellCall(provider, 3, uintptr(unsafe.Pointer(&service)), uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&browser)))) < 0 || browser == 0 {
		return false, nil
	}
	defer updateShellCall(browser, 2)
	var view uintptr
	if int32(updateShellCall(browser, 15, uintptr(unsafe.Pointer(&view)))) < 0 || view == 0 {
		return false, nil
	}
	defer updateShellCall(view, 2)
	folderView := updateShellQuery(view, "CDE725B0-CCC9-4519-917E-325D72FAB4CE") // IFolderView
	if folderView == 0 {
		return false, nil
	}
	defer updateShellCall(folderView, 2)
	iid = updateShellGUID("1AC3D9F0-175C-11D1-95BE-00609797EA4F") // IPersistFolder2
	var folder uintptr
	if int32(updateShellCall(folderView, 5, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&folder)))) < 0 || folder == 0 {
		return false, nil
	}
	defer updateShellCall(folder, 2)
	var actual uintptr
	if int32(updateShellCall(folder, 5, uintptr(unsafe.Pointer(&actual)))) < 0 || actual == 0 {
		return false, nil
	}
	defer syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree").Call(actual)
	equal, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ILIsEqual").Call(parent, actual)
	if equal == 0 {
		return false, nil
	}
	if updateShellSelectionIs(folderView, child) {
		return true, nil
	}
	// SELECT | DESELECTOTHERS | ENSUREVISIBLE | FOCUSED. No edit/open action.
	hr := updateShellCall(view, 14, child, 0x1|0x4|0x8|0x10)
	if int32(hr) < 0 {
		return false, fmt.Errorf("Windows could not select the preserved file (0x%08x)", uint32(hr))
	}
	// A newly opened view can discard selection while its enumeration finishes.
	// Poll its real selected PIDL on later turns before reporting completion.
	return false, nil
}

func updateShellSelectionIs(view, child uintptr) bool {
	var count int32
	if int32(updateShellCall(view, 7, 1, uintptr(unsafe.Pointer(&count)))) < 0 || count != 1 {
		return false
	}
	iid := updateShellGUID("000214F2-0000-0000-C000-000000000046") // IEnumIDList
	var items uintptr
	if int32(updateShellCall(view, 8, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&items)))) < 0 || items == 0 {
		return false
	}
	defer updateShellCall(items, 2)
	var selected uintptr
	var fetched uint32
	if int32(updateShellCall(items, 3, 1, uintptr(unsafe.Pointer(&selected)), uintptr(unsafe.Pointer(&fetched)))) < 0 || selected == 0 {
		return false
	}
	defer syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree").Call(selected)
	equal, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ILIsEqual").Call(child, selected)
	return fetched == 1 && equal != 0
}

func updateShellGUID(value string) syscall.GUID {
	wide, _ := syscall.UTF16PtrFromString("{" + value + "}")
	var id syscall.GUID
	hr, _, _ := syscall.NewLazyDLL("ole32.dll").NewProc("CLSIDFromString").Call(uintptr(unsafe.Pointer(wide)), uintptr(unsafe.Pointer(&id)))
	if int32(hr) < 0 {
		panic("Invalid fixed Shell interface identifier")
	}
	return id
}

func updateShellQuery(object uintptr, value string) uintptr {
	id := updateShellGUID(value)
	var result uintptr
	if int32(updateShellCall(object, 0, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&result)))) < 0 {
		return 0
	}
	return result
}

//go:uintptrescapes
func updateShellCall(object uintptr, slot int, args ...uintptr) uintptr {
	table := *(*uintptr)(unsafe.Pointer(object))
	method := *(*uintptr)(unsafe.Pointer(table + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	values := append([]uintptr{object}, args...)
	hr, _, _ := syscall.SyscallN(method, values...)
	return hr
}
