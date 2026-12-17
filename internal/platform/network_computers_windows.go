package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

var (
	netComputersAPI  = syscall.NewLazyDLL(filepath.Join(systemDir, "netapi32.dll"))
	netServerEnum    = netComputersAPI.NewProc("NetServerEnum")
	netComputersFree = netComputersAPI.NewProc("NetApiBufferFree")

	netConnections   = syscall.NewLazyDLL(filepath.Join(systemDir, "mpr.dll"))
	wnetOpenEnum     = netConnections.NewProc("WNetOpenEnumW")
	wnetEnumResource = netConnections.NewProc("WNetEnumResourceW")
	wnetCloseEnum    = netConnections.NewProc("WNetCloseEnum")

	shellNetworkLocation = folderShell.NewProc("SHGetSpecialFolderLocation")
	shellDesktopFolder   = folderShell.NewProc("SHGetDesktopFolder")
	shellStrRet          = syscall.NewLazyDLL(filepath.Join(systemDir, "shlwapi.dll")).NewProc("StrRetToBufW")
	comInitialize        = folderOLE.NewProc("CoInitializeEx")
	comUninitialize      = folderOLE.NewProc("CoUninitialize")
)

// NetworkComputers lists computers this Windows session can see, for the
// share browser: the computers in Explorer's Network folder, the ones the
// network browse list still announces, the servers behind the user's mapped
// and remembered drives, and the domain controller that signed them in.
// Every source is best effort; an empty list is not an error.
func NetworkComputers() ([]string, error) {
	seen := map[string]string{}
	add := func(name string) {
		name = strings.TrimPrefix(strings.TrimSpace(name), `\\`)
		if host, _, _ := strings.Cut(name, `\`); host != "" && !strings.ContainsAny(host, "/:@?*\"<>|\x00\r\n ") {
			if _, ok := seen[strings.ToUpper(host)]; !ok {
				seen[strings.ToUpper(host)] = host
			}
		}
	}
	for _, name := range shellNetworkComputers() {
		add(name)
	}
	for _, name := range browseListComputers() {
		add(name)
	}
	for _, scope := range []uint32{1, 3} { // RESOURCE_CONNECTED, RESOURCE_REMEMBERED
		for _, name := range connectedServers(scope) {
			add(name)
		}
	}
	add(os.Getenv("LOGONSERVER"))
	if host, err := os.Hostname(); err == nil {
		delete(seen, strings.ToUpper(host))
	}
	names := make([]string, 0, len(seen))
	for _, name := range seen {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	return names, nil
}

// browseListComputers reads the classic computer browse list. Networks
// without the Computer Browser service answer with an error, which is fine.
func browseListComputers() []string {
	type serverInfo100 struct {
		platform uint32
		name     *uint16
	}
	var data *serverInfo100
	var read, total uint32
	const maxPreferred = 0xFFFFFFFF
	const allTypes = 0xFFFFFFFF
	status, _, _ := netServerEnum.Call(0, 100, uintptr(unsafe.Pointer(&data)), maxPreferred, uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), allTypes, 0, 0)
	if data == nil {
		return nil
	}
	defer netComputersFree.Call(uintptr(unsafe.Pointer(data)))
	if status != 0 && status != 234 {
		return nil
	}
	var names []string
	for _, server := range unsafe.Slice(data, int(read)) {
		if server.name != nil {
			names = append(names, wideString(server.name))
		}
	}
	return names
}

// connectedServers lists the servers behind the user's mapped or remembered
// network drives and connections.
func connectedServers(scope uint32) []string {
	const anyType = 0
	var handle uintptr
	if status, _, _ := wnetOpenEnum.Call(uintptr(scope), anyType, 0, 0, uintptr(unsafe.Pointer(&handle))); status != 0 {
		return nil
	}
	defer wnetCloseEnum.Call(handle)
	// NETRESOURCEW: four DWORDs, then four string pointers.
	type netResource struct {
		scope, kind, display, usage      uint32
		local, remote, comment, provider *uint16
	}
	buf := make([]uint64, 2048) // 16 KiB, pointer aligned
	var names []string
	for {
		count := uint32(0xFFFFFFFF)
		size := uint32(len(buf) * 8)
		status, _, _ := wnetEnumResource.Call(handle, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if status != 0 || count == 0 {
			break
		}
		for _, res := range unsafe.Slice((*netResource)(unsafe.Pointer(&buf[0])), int(count)) {
			if res.remote != nil {
				names = append(names, wideString(res.remote))
			}
		}
		runtime.KeepAlive(buf)
	}
	return names
}

// shellNetworkComputers lists the computers Explorer's Network folder shows,
// which includes computers found by network discovery (WS-Discovery) on
// networks that no longer run the old browse list.
func shellNetworkComputers() []string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const apartment = 0x2
	if hr, _, _ := comInitialize.Call(0, apartment); int32(hr) < 0 {
		return nil
	}
	defer comUninitialize.Call()
	const networkFolder = 0x12 // CSIDL_NETWORK
	var pidl uintptr
	if hr, _, _ := shellNetworkLocation.Call(0, networkFolder, uintptr(unsafe.Pointer(&pidl))); int32(hr) < 0 || pidl == 0 {
		return nil
	}
	defer freeFolderItem.Call(pidl)
	var desktop uintptr
	if hr, _, _ := shellDesktopFolder.Call(uintptr(unsafe.Pointer(&desktop))); int32(hr) < 0 || desktop == 0 {
		return nil
	}
	defer shellCall(desktop, 2) // Release
	shellFolderID := syscall.GUID{Data1: 0x000214E6, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	var network uintptr
	// IShellFolder::BindToObject
	if hr := shellCall(desktop, 5, pidl, 0, uintptr(unsafe.Pointer(&shellFolderID)), uintptr(unsafe.Pointer(&network))); int32(hr) < 0 || network == 0 {
		return nil
	}
	defer shellCall(network, 2)
	const folders = 0x20 // SHCONTF_FOLDERS
	var items uintptr
	// IShellFolder::EnumObjects answers S_FALSE with no enumerator when the folder is empty.
	if hr := shellCall(network, 4, 0, folders, uintptr(unsafe.Pointer(&items))); int32(hr) < 0 || items == 0 {
		return nil
	}
	defer shellCall(items, 2)
	var names []string
	text := make([]uint16, 1024)
	strret := make([]uint64, 40) // STRRET is 272 bytes on 64-bit Windows; leave room.
	for len(names) < 1000 {
		var child uintptr
		var fetched uint32
		// IEnumIDList::Next
		if hr := shellCall(items, 3, 1, uintptr(unsafe.Pointer(&child)), uintptr(unsafe.Pointer(&fetched))); hr != 0 || fetched == 0 || child == 0 {
			break
		}
		const forParsing = 0x8000 // SHGDN_FORPARSING
		for i := range strret {
			strret[i] = 0
		}
		// IShellFolder::GetDisplayNameOf; StrRetToBufW frees any string it returns.
		if hr := shellCall(network, 11, child, forParsing, uintptr(unsafe.Pointer(&strret[0]))); hr == 0 {
			if hr, _, _ := shellStrRet.Call(uintptr(unsafe.Pointer(&strret[0])), child, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text))); hr == 0 {
				// Computers parse as \\NAME; media players and other devices do not.
				if name := syscall.UTF16ToString(text); strings.HasPrefix(name, `\\`) && !strings.Contains(name[2:], `\`) {
					names = append(names, name)
				}
			}
		}
		freeFolderItem.Call(child)
	}
	runtime.KeepAlive(strret)
	runtime.KeepAlive(text)
	return names
}

// shellCall calls method index of a COM object's virtual table. Callers pass
// pointers converted to uintptr in the call itself.
//
//go:uintptrescapes
func shellCall(object uintptr, method int, args ...uintptr) uintptr {
	table := *(*uintptr)(unsafe.Pointer(object))
	fn := *(*uintptr)(unsafe.Pointer(table + uintptr(method)*unsafe.Sizeof(uintptr(0))))
	values := make([]uintptr, 1, len(args)+1)
	values[0] = object
	values = append(values, args...)
	hr, _, _ := syscall.SyscallN(fn, values...)
	return hr
}

func wideString(p *uint16) string {
	var letters []uint16
	for ptr := p; *ptr != 0; ptr = (*uint16)(unsafe.Add(unsafe.Pointer(ptr), 2)) {
		letters = append(letters, *ptr)
	}
	return syscall.UTF16ToString(letters)
}
