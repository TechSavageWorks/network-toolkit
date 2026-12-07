package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// This receipt is written only after a committed stage and its binaries have
// been verified and the separate rollback slot has been retained. It authorizes
// only the final fixed stage members, never a caller-supplied deletion path.
type updateCleanupReceipt struct {
	Format string            `json:"format"`
	Dir    string            `json:"dir"`
	Files  map[string]string `json:"files"`
}

var cleanupStageNames = []string{"previous.exe", "ready", "helper-ready", "update-progress.txt", "update-result.txt", "plan.json"}

func cleanupReceiptPath(root, dir string) string {
	return filepath.Join(root, "cleanup-"+updateHash([]byte(dir))+".json")
}

func cleanupStageWithReceipt(root string, c completedUpdate, protected ...string) error {
	if _, err := readRetainedUpdate(root); err != nil {
		return err
	}
	r := updateCleanupReceipt{Format: "NetworkToolkitCleanup/1", Dir: c.dir, Files: map[string]string{}}
	for _, name := range cleanupStageNames {
		path := filepath.Join(c.dir, name)
		for _, keep := range protected {
			if updateNamingSamePath(path, keep) {
				return errors.New("The current app or required rollback copy was preserved")
			}
		}
		b, err := updateNamingReadFile(path, updateMaxEXE)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if name == "previous.exe" && updateHash(b) != c.plan.OriginalSHA256 {
			return errors.New("Stage rollback copy changed; it was preserved")
		}
		r.Files[name] = updateHash(b)
	}
	data, _ := json.Marshal(r)
	path := cleanupReceiptPath(root, c.dir)
	// Never overwrite a previous authorization after contents have changed.
	if err := updateWriteExclusive(path, data, 0600); err != nil {
		return err
	}
	return finishUpdateCleanupReceipt(root, path, r, protected...)
}

func finishUpdateCleanupReceipt(root, path string, r updateCleanupReceipt, protected ...string) error {
	if r.Format != "NetworkToolkitCleanup/1" || !filepath.IsAbs(r.Dir) || !strings.HasPrefix(filepath.Base(r.Dir), ".network-toolkit-update-") || !updateNamingSamePath(path, cleanupReceiptPath(root, r.Dir)) {
		return errors.New("Cleanup receipt is invalid; files were preserved")
	}
	parent := filepath.Dir(r.Dir)
	allowed := updateNamingSamePath(parent, root)
	for _, keep := range protected {
		allowed = allowed || updateNamingSamePath(parent, filepath.Dir(keep))
	}
	if !allowed || updateNamingCheckDirectory(parent) != nil {
		return errors.New("Cleanup stage is outside this installation; files were preserved")
	}
	// Reverify the actual rollback slot before touching its redundant stage copy.
	if _, err := readRetainedUpdate(root); err != nil {
		return err
	}
	for name, digest := range r.Files {
		known := false
		for _, candidate := range cleanupStageNames {
			known = known || name == candidate
		}
		b, err := hex.DecodeString(digest)
		if !known || err != nil || len(b) != 32 {
			return errors.New("Cleanup receipt contains an unknown member; files were preserved")
		}
		for _, keep := range protected {
			if updateNamingSamePath(filepath.Join(r.Dir, name), keep) {
				return errors.New("The current app or required rollback copy was preserved")
			}
		}
	}
	if _, err := os.Lstat(r.Dir); os.IsNotExist(err) {
		return os.Remove(path)
	} else if err != nil {
		return err
	}
	if err := updateNamingCheckDirectory(r.Dir); err != nil {
		return err
	}
	for _, name := range cleanupStageNames {
		if digest, ok := r.Files[name]; ok {
			if err := removeRetentionHash(filepath.Join(r.Dir, name), digest); err != nil {
				return err
			}
		}
	}
	// Rmdir deliberately refuses unknown members. Never recursively remove a stage.
	if err := os.Remove(r.Dir); err != nil {
		return err
	}
	return os.Remove(path)
}

func resumeUpdateCleanupReceipts(root, exe string) (map[string]bool, error) {
	dirs := map[string]bool{}
	entries, err := os.ReadDir(root)
	if err != nil {
		return dirs, err
	}
	var messages, files []string
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "cleanup-") || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(root, entry.Name())
		b, err := updateNamingReadFile(path, 32<<10)
		var receipt updateCleanupReceipt
		if err == nil {
			err = json.Unmarshal(b, &receipt)
		}
		if err == nil {
			err = finishUpdateCleanupReceipt(root, path, receipt, exe, filepath.Join(root, "previous.exe"))
		}
		if receipt.Dir != "" && updateNamingSamePath(path, cleanupReceiptPath(root, receipt.Dir)) {
			dirs[receipt.Dir] = true
		}
		if err != nil {
			failure := cleanupFailure(err, path).(*updateCleanupFailure)
			messages = append(messages, failure.message)
			files = append(files, failure.files...)
		}
	}
	if len(messages) != 0 {
		return dirs, &updateCleanupFailure{message: strings.Join(messages, "; "), files: files}
	}
	return dirs, nil
}
