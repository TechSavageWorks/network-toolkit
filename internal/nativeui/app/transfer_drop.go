package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	ui "networktoolkit/internal/nativeui"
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
			if x.PointerWithin(list.dropTarget, at) {
				c.confirmTransfer(action, items)
				return true
			}
		}
		return false
	}
}

// Explorer-to-Local is a copy, never a move, using the same guarded engine
// path as Paste. An existing destination is not silently overwritten.
func (v *rbView) copyLocalDrops(paths []string) {
	c, p := v.c, v.c.local
	if c.busy || c.connecting || p.loading || !p.loaded || p.path == "" || c.page.x == nil {
		c.setNote("Open a local destination folder before dropping files.", "error")
		return
	}
	if len(paths) == 0 || len(paths) > 128 {
		return
	}
	request, dest := p.request, p.path
	paths = append([]string(nil), paths...)
	valid := func() bool {
		return c.page.x != nil && !c.busy && !c.connecting && !p.loading && p.loaded &&
			p.request == request && p.path == dest
	}
	Go(c.page.shell, func() ([]rbEntry, error) {
		items := make([]rbEntry, 0, len(paths))
		for _, path := range paths {
			name, dir, err := LocalTransferEntry(path)
			if err != nil {
				return nil, fmt.Errorf("could not copy %s: %w", filepath.Base(path), err)
			}
			target := rbJoinLocal(dest, name)
			if strings.EqualFold(filepath.Clean(target), filepath.Clean(path)) {
				return nil, errors.New("drop files into a different folder")
			}
			items = append(items, rbEntry{Name: name, Path: path, Directory: dir})
		}
		return items, nil
	}, func(items []rbEntry, err error) {
		if err != nil {
			c.setNote(err.Error(), "error")
			return
		}
		if !valid() {
			c.setNote("The local folder changed. Drop the files again.", "error")
			return
		}
		var dialog *ui.Dialog
		cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dialog.Close() })
		copyBtn := ui.NewButton("Copy", "", ui.BtnPrimary, func() {
			dialog.Close()
			if !valid() {
				c.setNote("The local folder changed. Drop the files again.", "error")
				return
			}
			c.perform(rbOp{action: "paste", side: "local", entries: items, dest: dest})
		})
		body := ui.VBox(8,
			para(fmt.Sprintf("Copy %d item(s) into this folder? Originals stay unchanged. Existing files are not replaced.", len(items)), 12, ui.ToneText),
			para(dest, 11, ui.ToneMuted))
		dialog = ui.NewDialog("Copy files from Windows Explorer", body, cancel, copyBtn)
		dialog.Show(c.page.x)
	})
}
