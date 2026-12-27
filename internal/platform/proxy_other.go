//go:build !windows

package platform

// ReadSystemProxy is Windows only; other systems have no single setting.
func ReadSystemProxy() SystemProxy { return SystemProxy{} }
