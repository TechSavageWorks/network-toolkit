package speedtest

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"syscall"
)

// CREATE_NEW prevents replacement. Delete-on-close ties cleanup to the open file object,
// even after cancellation or process termination. A replacement pathname is never removed.
func newShareFile(folder string) (*os.File, error) {
	var nonce [16]byte
	rand.Read(nonce[:])
	path := filepath.Join(folder, "network-toolkit-speed-"+hex.EncodeToString(nonce[:])+".tmp")
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	const deleteAccess = 0x10000
	const deleteOnClose = 0x04000000
	handle, err := syscall.CreateFile(ptr, syscall.GENERIC_WRITE|deleteAccess, 0, nil, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL|deleteOnClose, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}
