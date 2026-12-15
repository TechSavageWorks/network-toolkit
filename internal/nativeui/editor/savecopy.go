package editor

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

func canSaveCopy(d *Document) bool {
	return d != nil && d.editBlocked() == "" && d.openingInput == 0 && !d.moved
}

// saveCopy writes the active text without adopting the destination or
// acknowledging the saved revision. In particular it never invokes afterSave.
func (e *Editor) saveCopy() {
	d := e.active
	if !canSaveCopy(d) {
		return
	}
	name := d.Name()
	ext := filepath.Ext(name)
	suggestion := strings.TrimSuffix(name, ext) + " - Copy" + ext
	if d.Kind == "local" && filepath.IsAbs(d.Path) {
		suggestion = filepath.Join(filepath.Dir(d.Path), suggestion)
	}
	path, err := e.pickCopy(suggestion)
	if err != nil {
		if err != errCancelled {
			e.setMessage(err.Error(), true)
		}
		return
	}
	if !canSaveCopy(d) || e.active != d {
		return
	}
	e.writeCopy(d, name, Request{Path: path, Format: &d.Format})
}

type copyResult struct {
	Path         string `json:"path"`
	ExistingHash string `json:"existingHash"`
}

func (e *Editor) writeCopy(d *Document, name string, req Request) {
	// Capture the UI's format before dispatch, and use the engine revision
	// after all pending edits preceding this click. A confirmed retry keeps
	// that same revision rather than silently exporting a newer one.
	format := *req.Format
	req.Format = &format
	req.Lease, req.Action = d.Lease, "save-copy"
	e.setMessage("Saving a copy of "+name+"...", false)
	d.enqueue(func(ctx context.Context) func() {
		if req.CopyIfHash == "" {
			req.Revision = d.rev
		}
		var result copyResult
		err := d.backend.Buffer(ctx, d.UID, req, &result)
		if err == nil && result.Path == "" && result.ExistingHash == "" {
			err = errors.New("The file copy was not confirmed.")
		}
		return func() {
			if err != nil {
				e.setMessage("Could not save a copy: "+err.Error(), true)
				return
			}
			if result.ExistingHash != "" {
				e.setMessage("The copy destination already exists.", false)
				if canSaveCopy(d) && e.active == d {
					e.ask(askOptions{title: "Replace existing file?", message: req.Path + " already exists. Replace it with this copy? The open document will not change.", accept: "Replace file"}, func(string) {
						if canSaveCopy(d) && e.active == d {
							req.CopyIfHash = result.ExistingHash
							e.writeCopy(d, name, req)
						}
					})
				}
				return
			}
			e.setMessage("Saved a copy of "+name+".", false)
		}
	})
}
