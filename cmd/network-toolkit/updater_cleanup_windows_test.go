//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestUpdateCleanupWindowsTemporaryFailureKeepsRollback(t *testing.T) {
	retentionTestResetState(t)
	for _, mode := range []string{"locked", "readonly", "late-metadata-locked"} {
		t.Run(mode, func(t *testing.T) {
			exeDir := t.TempDir()
			root, err := updateStorageRoot(t.TempDir(), exeDir)
			if err != nil {
				t.Fatal(err)
			}
			c := retentionTestStage(t, root, exeDir, "1.17.60", "1.17.61")
			exe := filepath.Join(exeDir, updateStableExecutableName)
			namingTestWrite(t, exe, updateTestPE("1.17.61"))
			path := filepath.Join(exeDir, ".network-toolkit-swap-"+c.plan.Nonce+"-previous.exe")
			namingTestWrite(t, path, c.previous)
			if mode == "late-metadata-locked" {
				path = filepath.Join(c.dir, "ready")
			}
			wide, _ := syscall.UTF16PtrFromString(path)
			var unlock func()
			if mode != "readonly" {
				handle, err := syscall.CreateFile(wide, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				unlock = func() { syscall.CloseHandle(handle) }
			} else {
				if err := syscall.SetFileAttributes(wide, syscall.FILE_ATTRIBUTE_READONLY); err != nil {
					t.Fatal(err)
				}
				unlock = func() { syscall.SetFileAttributes(wide, syscall.FILE_ATTRIBUTE_NORMAL) }
			}
			defer func() {
				if unlock != nil {
					unlock()
				}
			}()
			err = updateRetainAndName(root, exe, "1.17.61", c.dir)
			var failure *updateCleanupFailure
			// Go may clear a read-only attribute while deleting an owned file;
			// the real lock cases must remain pending until the handle is closed.
			if (mode != "readonly" || err != nil) && (!errors.As(err, &failure) || len(failure.files) != 1 || failure.files[0] != path) {
				t.Fatalf("wrong retained failure: %v", err)
			}
			assertKept := func() {
				if updateHash(namingTestBytes(t, exe)) != c.plan.CandidateSHA256 {
					t.Fatal("current app changed")
				}
				if updateHash(namingTestBytes(t, filepath.Join(root, "previous.exe"))) != c.plan.OriginalSHA256 {
					t.Fatal("rollback changed")
				}
			}
			assertKept()
			if mode == "late-metadata-locked" {
				if _, err := os.Stat(filepath.Join(c.dir, "previous.exe")); !os.IsNotExist(err) {
					t.Fatal("fixture did not reach partial cleanup")
				}
			}
			unlock()
			unlock = nil
			if err = updateRetainAndName(root, exe, "1.17.61", c.dir); err != nil {
				t.Fatal(err)
			}
			assertKept()
			if _, err = os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("verified stale file remains: %v", err)
			}
		})
	}
}
