package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// LocalTransferEntry validates an OS-picked path before an upload. Do not
// follow links or interpret internet/Windows shortcuts as file drop sources.
func LocalTransferEntry(path string) (name string, directory bool, err error) {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\.\`) || strings.HasPrefix(path, `\\?\`) {
		return "", false, errors.New("Select a regular file or folder on this computer.")
	}
	volume := filepath.VolumeName(path)
	name = filepath.Base(path)
	if strings.Contains(path[len(volume):], ":") || !srvValidName(name) || strings.HasSuffix(strings.ToLower(name), ".lnk") || strings.HasSuffix(strings.ToLower(name), ".url") {
		return "", false, errors.New("Unsupported file or folder name.")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", false, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return "", false, errors.New("Links and special files cannot be uploaded.")
	}
	return name, info.IsDir(), nil
}
