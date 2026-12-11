//go:build !windows

package tools

import (
	"errors"
	"networktoolkit/internal/nativeui/app"
)

func chooseShareFolder(_ *app.Shell, done func(string, error)) {
	done("", errors.New("File Share testing requires Windows."))
}
