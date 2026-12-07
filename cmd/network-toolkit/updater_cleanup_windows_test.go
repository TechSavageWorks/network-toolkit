//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestUpdateCleanupWindowsRevealSelectsExactFile(t *testing.T) {
	if os.Getenv("NTK_UPDATE_CLEANUP_WINDOWS") != "1" {
		t.Skip("hosted synthetic Explorer selection only")
	}
	path := filepath.Join(t.TempDir(), "preserved file, [1].exe")
	if err := os.WriteFile(path, []byte("synthetic preserved file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := showUpdateCleanupFile(path); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	// Inspect only the exact temporary folder this action opened; do not touch
	// any other Explorer window. Spaces and commas exercise exact item identity.
	script := `$ErrorActionPreference='Stop'
Write-Output 'Starting exact selection observer'
$path=$env:NTK_CLEANUP_REVEAL_PATH
$folder=[IO.Path]::GetDirectoryName($path)
$shell=New-Object -ComObject Shell.Application
$deadline=[DateTime]::UtcNow.AddSeconds(25)
$seen=@{}
do {
 foreach($window in @($shell.Windows())) {
  try {
   $actualFolder=[string]$window.Document.Folder.Self.Path
   $seen[$actualFolder]=@{selected=@($window.Document.SelectedItems() | ForEach-Object { $_.Path });items=@($window.Document.Folder.Items() | ForEach-Object { $_.Path })}
   if($window.Document.Folder.Self.Path -eq $folder) {
    $selected=$window.Document.SelectedItems()
    if($selected.Count -eq 1 -and $selected.Item(0).Path -eq $path) { Write-Output 'Exact preserved file selected'; $window.Quit(); exit 0 }
   }
  } catch { $seen['observerError']=[string]$_ }
 }
 Start-Sleep -Milliseconds 100
} while([DateTime]::UtcNow -lt $deadline)
@{expected=$path;folders=$seen}|ConvertTo-Json -Depth 5|Write-Output
# Diagnostic positive controls run only after the production action has failed
# the unchanged selection gate. They cannot turn this test into a pass.
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class RevealDiagnostic {
 [DllImport("shell32.dll", CharSet=CharSet.Unicode)] public static extern int SHParseDisplayName(string path, IntPtr bind, out IntPtr item, uint flags, IntPtr attributes);
 [DllImport("shell32.dll")] public static extern int SHOpenFolderAndSelectItems(IntPtr item, uint count, IntPtr children, uint flags);
 [DllImport("ole32.dll")] public static extern void CoTaskMemFree(IntPtr item);
 public static int Reveal(string path) { IntPtr item; int hr=SHParseDisplayName(path,IntPtr.Zero,out item,0,IntPtr.Zero); if(hr<0)return hr;try{return SHOpenFolderAndSelectItems(item,0,IntPtr.Zero,0);}finally{CoTaskMemFree(item);} }
}
'@
$nativeResult=[RevealDiagnostic]::Reveal($path)
Start-Sleep -Milliseconds 1500
foreach($window in @($shell.Windows())) {
 if($window.Document.Folder.Self.Path -ne $folder){continue}
 $afterNative=@($window.Document.SelectedItems() | ForEach-Object { $_.Path })
 $item=$window.Document.Folder.ParseName([IO.Path]::GetFileName($path))
 $window.Document.SelectItem($item,29)
 Start-Sleep -Milliseconds 300
 @{nativeResult=$nativeResult;afterNative=$afterNative;afterSelectItem=@($window.Document.SelectedItems() | ForEach-Object { $_.Path })}|ConvertTo-Json -Depth 4|Write-Output
 $window.Quit()
}
throw 'Explorer did not select the exact preserved file'
`
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "NTK_CLEANUP_REVEAL_PATH="+path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("reveal: %v\n%s", err, output)
	}
	if string(namingTestBytes(t, path)) != "synthetic preserved file" {
		t.Fatal("reveal changed the preserved file")
	}
}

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
