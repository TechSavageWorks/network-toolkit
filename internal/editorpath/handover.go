// Package editorpath checks which local documents can move between independent editors.
package editorpath

import (
	"errors"
	"regexp"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

var drive = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// CheckHandover rejects paths whose contents depend on a network connection or
// cannot be identified unambiguously by both editor processes.
func CheckHandover(path string) error {
	return checkHandover(path, runtime.GOOS == "windows", remoteDrive)
}

func checkHandover(p string, windows bool, networkDrive func(string) bool) error {
	invalid := errors.New("A tab's file path is not a path on this computer.")
	if p == "" || len(p) > 4096 || !utf8.ValidString(p) || strings.ContainsFunc(p, unicode.IsControl) {
		return invalid
	}
	if windows {
		// A drive letter, and no other colon (no alternate data stream).
		if !drive.MatchString(p) || strings.Contains(p[2:], ":") {
			return invalid
		}
	} else if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return invalid
	}
	for _, element := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if element == "." || element == ".." {
			return invalid
		}
	}
	if networkDrive(p) {
		return errors.New("A file on a network drive stays with Network Toolkit.")
	}
	return nil
}
