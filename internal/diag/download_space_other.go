//go:build !windows && !linux

package diag

import "errors"

func availableDownloadSpace(dir string) (uint64, error) {
	return 0, errors.New("free space checks for temporary downloads require Windows or Linux")
}
