package app

import (
	"errors"
	ui "networktoolkit/internal/nativeui"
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

// paneDrop snapshots the selection and both folders when the drag starts. It
// reuses the button's confirmation and transfer queue, never moves originals,
// and never treats a stale or covered pane as a valid drop destination.
func (c *rbClient) paneDrop(from string) func(*ui.Ctx, ui.Point) bool {
	if !c.connected || c.busy || c.local.loading || c.remote.loading || !c.local.loaded || !c.remote.loaded {
		return nil
	}
	items := c.pane(from).chosen()
	if len(items) == 0 {
		return nil
	}
	action, target := "upload", c.remote
	if from == "remote" {
		action, target = "download", c.local
	}
	epoch, lr, rr := c.epoch, c.local.request, c.remote.request
	local, remote := c.local.path, c.remote.path
	return func(x *ui.Ctx, at ui.Point) bool {
		if !c.connected || c.busy || c.local.loading || c.remote.loading ||
			c.epoch != epoch || c.local.request != lr || c.remote.request != rr ||
			c.local.path != local || c.remote.path != remote {
			return false
		}
		for _, list := range target.lists {
			if x.PointerTarget(at) == list {
				c.confirmTransfer(action, items)
				return true
			}
		}
		return false
	}
}
