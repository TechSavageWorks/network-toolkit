package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"

	ui "networktoolkit/internal/nativeui"
)

type sharedDropFile struct {
	path   string
	info   os.FileInfo
	name   string
	choice string
}

func (v *srvView) sameDropFolder(root, folder string, epoch int) bool {
	return v.visible() && v.loaded && v.listErr == "" && root != "" && v.status != nil &&
		v.status.Root == root && v.currentRoot() == root && v.root == root &&
		v.folder == folder && v.dropFolder == folder && v.dropEpoch == epoch
}

// Validate the entire selection before displaying the review or copying bytes.
func inspectSharedFiles(paths []string) ([]sharedDropFile, error) {
	if len(paths) == 0 || len(paths) > 100 {
		return nil, errors.New("select between one and 100 regular files")
	}
	items := make([]sharedDropFile, 0, len(paths))
	for _, path := range paths {
		name, directory, err := LocalTransferEntry(path)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if directory || !info.Mode().IsRegular() || info.Size() > 512<<20 {
			return nil, fmt.Errorf("%s: choose regular files up to 512 MiB; use Add by local path for folders or larger files", name)
		}
		items = append(items, sharedDropFile{path: path, name: name, info: info, choice: "copy"})
	}
	return items, nil
}

func (v *srvView) reviewSharedFiles(paths []string) {
	root, folder, epoch := v.root, v.folder, v.dropEpoch
	valid := func() bool { return v.sameDropFolder(root, folder, epoch) }
	if !valid() {
		v.shell().Toast("Refresh the intended shared folder before adding files.", "error")
		return
	}
	Go(v.shell(), func() ([]sharedDropFile, error) { return inspectSharedFiles(paths) }, func(items []sharedDropFile, err error) {
		if err != nil {
			v.shell().Toast(err.Error(), "error")
			return
		}
		if !valid() {
			v.shell().Toast("The shared folder changed. Select the files again.", "error")
			return
		}
		existing := make(map[string]bool)
		for _, e := range v.shared.entries {
			existing[strings.ToLower(e.Name)] = true
		}
		rows := ui.VBox(6)
		for i := range items {
			item := &items[i]
			if existing[strings.ToLower(item.name)] {
				item.choice = "skip"
			}
			name := ui.NewTextField("Destination filename", func(s string) { item.name = s })
			name.SetValue(item.name)
			name.Grow = 1
			options := []ui.Option{{Value: "copy", Text: "Copy"}, {Value: "skip", Text: "Skip"}}
			if item.choice == "skip" {
				options = append(options, ui.Option{Value: "overwrite", Text: "Overwrite"})
			}
			mode := ui.NewSelect(options, item.choice, func(s string) { item.choice = s })
			rows.Children = append(rows.Children, ui.Text(filepath.Base(item.path), 12, ui.WeightBold, ui.ToneText), ui.HBox(6, mode, name))
		}
		scroll := ui.NewScroll(rows)
		scroll.FixedH = min(260, float64(len(items))*68)
		var dialog *ui.Dialog
		cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dialog.Close() })
		copyB := ui.NewButton("Copy files", "", ui.BtnPrimary, func() {
			if !valid() {
				dialog.Close()
				v.shell().Toast("The shared folder changed. Select the files again.", "error")
				return
			}
			seen := make(map[string]bool)
			var plan []sharedDropFile
			for _, item := range items {
				if item.choice == "skip" {
					continue
				}
				key := strings.ToLower(item.name)
				if !srvValidName(item.name) || strings.HasSuffix(key, ".lnk") || strings.HasSuffix(key, ".url") || seen[key] {
					v.shell().Toast("Choose a valid, unique destination filename for each file.", "error")
					return
				}
				if item.choice == "overwrite" && !strings.EqualFold(item.name, filepath.Base(item.path)) {
					v.shell().Toast("Choose Copy for a renamed file. Overwrite applies only to the original name.", "error")
					return
				}
				if existing[key] && item.choice != "overwrite" {
					v.shell().Toast("Rename the file, skip it, or select Overwrite for the existing file.", "error")
					return
				}
				seen[key] = true
				plan = append(plan, item)
			}
			dialog.Close()
			if len(plan) != 0 {
				v.copySharedFiles(root, folder, plan, valid)
			}
		})
		dialog = ui.NewDialog("Copy files to shared folder", ui.VBox(8, para(filepath.Join(root, folder), 12, ui.ToneText), scroll), cancel, copyB)
		dialog.Show(v.page.x)
	})
}

func (v *srvView) copySharedFiles(root, folder string, plan []sharedDropFile, valid func() bool) {
	ctx, cancel := context.WithCancel(context.Background())
	status := para("", 12, ui.ToneText)
	stop := ui.NewButton("Cancel", "", ui.BtnGhost, cancel)
	progress := ui.NewDialog("Copying files", status, stop)
	progress.OnClose = cancel
	progress.Show(v.page.x)
	var next func(int)
	next = func(i int) {
		if ctx.Err() != nil || !valid() || i == len(plan) {
			cancel()
			progress.Close()
			v.shell().Toast(fmt.Sprintf("Copied %d of %d files.", i, len(plan)), "info")
			if valid() {
				v.loadFiles(folder, true)
			}
			return
		}
		item := plan[i]
		status.Text = fmt.Sprintf("Copying %s (%d of %d)", item.name, i+1, len(plan))
		v.page.layout()
		Go(v.shell(), func() (any, error) {
			return nil, v.sendSharedFile(ctx, root, folder, item)
		}, func(_ any, err error) {
			if err != nil {
				cancel()
				progress.Close()
				v.shell().Toast(fmt.Sprintf("Copied %d of %d files. %s: %v", i, len(plan), item.name, err), "error")
				if valid() {
					v.loadFiles(folder, true)
				}
				return
			}
			next(i + 1)
		})
	}
	next(0)
}

func (v *srvView) sendSharedFile(ctx context.Context, root, folder string, item sharedDropFile) error {
	file, err := os.Open(item.path)
	if err != nil {
		return err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(current, item.info) || !current.Mode().IsRegular() {
		return errors.New("the source changed after review; select it again")
	}
	destination, err := json.Marshal(map[string]any{"protocol": v.proto, "root": root, "path": folder, "name": item.name, "overwrite": item.choice == "overwrite"})
	if err != nil {
		return err
	}
	// Build just the multipart headers and trailer in memory. The server
	// streams and stages the bytes and rechecks the shared root at publish.
	var frame bytes.Buffer
	form := multipart.NewWriter(&frame)
	if err = form.WriteField("destination", string(destination)); err != nil {
		return err
	}
	if _, err = form.CreateFormFile("file", filepath.Base(item.path)); err != nil {
		return err
	}
	split := frame.Len()
	if err = form.Close(); err != nil {
		return err
	}
	data := frame.Bytes()
	return v.shell().Engine.PostRaw(ctx, "/api/transfer/drop-upload", form.FormDataContentType(),
		io.MultiReader(bytes.NewReader(data[:split]), file, bytes.NewReader(data[split:])), nil)
}
