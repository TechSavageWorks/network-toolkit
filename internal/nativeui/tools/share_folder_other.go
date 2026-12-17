//go:build !windows

package tools

import (
	"errors"
	"networktoolkit/internal/nativeui/app"
)

func chooseShareFolder(_ *app.Shell, done func(string, error)) {
	done("", errors.New("File Share testing requires Windows."))
}

func serverDiskShares(string) ([]string, error) {
	return nil, errors.New("Browsing SMB shares requires Windows.")
}

func networkComputers() ([]string, error) {
	return nil, errors.New("Browsing network computers requires Windows.")
}
