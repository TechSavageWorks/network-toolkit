//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

// ReadSystemProxy reads the signed-in user's Internet settings.
func ReadSystemProxy() SystemProxy {
	path, err := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`)
	if err != nil {
		return SystemProxy{}
	}
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, path, 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return SystemProxy{}
	}
	defer syscall.RegCloseKey(key)
	out := SystemProxy{Script: registryText(key, "AutoConfigURL") != ""}
	if registryNumber(key, "ProxyEnable") != 0 {
		out.Server = parseProxyServer(registryText(key, "ProxyServer"))
	}
	return out
}

func registryText(key syscall.Handle, name string) string {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return ""
	}
	buffer := make([]uint16, 4096)
	size := uint32((len(buffer) - 1) * 2)
	var kind uint32
	if syscall.RegQueryValueEx(key, n, nil, &kind, (*byte)(unsafe.Pointer(&buffer[0])), &size) != nil || (kind != syscall.REG_SZ && kind != syscall.REG_EXPAND_SZ) {
		return ""
	}
	return syscall.UTF16ToString(buffer)
}

func registryNumber(key syscall.Handle, name string) uint32 {
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	var value, kind uint32
	size := uint32(unsafe.Sizeof(value))
	if syscall.RegQueryValueEx(key, n, nil, &kind, (*byte)(unsafe.Pointer(&value)), &size) != nil || kind != syscall.REG_DWORD {
		return 0
	}
	return value
}
