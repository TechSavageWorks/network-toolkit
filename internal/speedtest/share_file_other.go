//go:build !windows

package speedtest

import (
	"errors"
	"os"
)

func newShareFile(folder string) (*os.File, error) {
	return nil, errors.New("File Share testing requires Windows.")
}
