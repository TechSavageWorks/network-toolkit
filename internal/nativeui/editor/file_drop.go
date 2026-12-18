package editor

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// windowDocumentLimit matches the engine's editorWindowDocumentLimit: the
// documents one editor window may hold. editorDropLimit is how many files one
// drop may open.
const (
	windowDocumentLimit = 1000
	editorDropLimit     = 100
)

const tooManyDocuments = "Close an editor tab before opening more documents (1,000 per window)."

func (e *Editor) acceptsFileDrop(x *ui.Ctx, at ui.Point) bool {
	target := x.PointerTarget(at)
	return target != nil && target == ui.HitTest(e.body, at)
}

func (e *Editor) FileDropInterest() (bool, bool) {
	return true, !e.fileDropBusy && !e.fileDropBlocked() && len(e.docs) < windowDocumentLimit
}

func (e *Editor) fileDropBlocked() bool {
	return e.closing || e.handoverBusy() || e.dialogOpen() || e.tabDrag != nil || e.away != nil
}

// Like Classic, dropping from Explorer creates a named draft instead of
// binding the active document to the source path.
func (e *Editor) receiveFileDrop(x *ui.Ctx, ev *ui.Event) bool {
	// Classic accepts external files anywhere on the editor overlay.
	// Nested file panes get the event first; the internal sidebar-to-
	// document gesture still accepts only the document area.
	if !x.PointerWithin(e, ev.Pos) {
		return false
	}
	if e.fileDropBusy || e.fileDropBlocked() {
		e.setMessage("Finish the current editor operation before dropping files.", true)
		return true
	}
	if len(ev.Files) == 0 || len(ev.Files) > editorDropLimit {
		e.setMessage(fmt.Sprintf("Drop up to %d files at once. Drop files, not folders.", editorDropLimit), true)
		return true
	}
	paths, pos := append([]string(nil), ev.Files...), ev.Pos
	e.fileDropBusy = true
	e.setMessage("Checking dropped files…", false)
	go func() {
		var valid []string
		var err error
		seen := map[string]bool{}
		for _, path := range paths {
			name, directory, check := app.LocalTransferEntry(path)
			if check != nil {
				err = fmt.Errorf("could not open %s: %w", filepath.Base(path), check)
				break
			}
			if directory {
				err = fmt.Errorf("%s is a folder. Drop files to open them as documents", name)
				break
			}
			path = filepath.Clean(path)
			key := strings.ToLower(path)
			if !seen[key] {
				seen[key] = true
				valid = append(valid, path)
			}
		}
		e.post(func() {
			e.fileDropBusy = false
			if e.fileDropBlocked() || !x.PointerWithin(e, pos) {
				e.setMessage("The editor changed while checking dropped files. Drop them again.", true)
				return
			}
			if err != nil {
				e.setMessage(err.Error(), true)
				return
			}
			if len(e.docs)+len(valid) > windowDocumentLimit {
				e.setMessage(tooManyDocuments, true)
				return
			}
			for _, path := range valid {
				e.importDroppedFile(path)
			}
		})
	}()
	return true
}

func (e *Editor) importDroppedFile(path string) {
	d := newDocument(e.backend, e.post, e.refresh)
	d.onEdit = func(line, removed, inserted, from, to, length int64) {
		e.find.edited(d, line, removed, inserted, from, to, length)
	}
	d.ID, d.Path, d.Kind, d.Source, d.Untitled = "desktop:"+d.UID, filepath.Base(path), "localDraft", "Desktop import", true
	ctx, cancel := context.WithCancel(d.ctx)
	if e.imports == nil {
		e.imports = map[*Document]func(){}
	}
	e.imports[d] = cancel
	e.add(d)
	e.setMessage("Importing "+d.Name()+"…", false)
	d.openWithInput(ctx, "upload", func(ctx context.Context, lease uint64) error {
		return streamDroppedFile(ctx, path, func(req Request) error {
			req.Lease = lease
			return d.backend.Buffer(ctx, d.UID, req, nil)
		})
	}, func(err error) {
		delete(e.imports, d)
		cancel()
		if e.indexOf(d) < 0 {
			// Close releases any lease acquired while this tab was opening.
			return
		}
		if err != nil {
			e.drop(d)
			e.setMessage("Could not import "+d.Name()+": "+err.Error(), true)
			return
		}
		e.setMessage("Imported desktop file. Use Save copy to export changes.", false)
		if e.x != nil && e.active == d {
			e.view.focus(e.x)
		}
	})
}

// This is the same byte-import sequence as Classic, with bounded memory.
func streamDroppedFile(ctx context.Context, path string, send func(Request) error) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("drop a regular file, not a folder or link")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	openInfo, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, openInfo) {
		return fmt.Errorf("the source file changed, drop it again")
	}
	buf := make([]byte, 1<<20)
	var offset int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := f.Read(buf)
		if n > 0 {
			if err := send(Request{Action: "import-chunk", Offset: offset, Data: buf[:n]}); err != nil {
				return err
			}
			offset += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	end, err := f.Stat()
	if err != nil {
		return err
	}
	if !end.ModTime().Equal(info.ModTime()) || end.Size() != info.Size() || offset != info.Size() {
		return fmt.Errorf("the source file changed, drop it again")
	}
	return send(Request{Action: "import-finish", Size: offset})
}

// The actual living file-browser gesture supplies these references. The
// Editor never turns an arbitrary remote path into a local file open.
func (e *Editor) dropSidebarFiles(x *ui.Ctx, at ui.Point, files []app.EditorFileRef, reason string) bool {
	if !e.acceptsFileDrop(x, at) {
		return false
	}
	if reason != "" {
		e.setMessage(reason, true)
		return true
	}
	if e.fileDropBusy || e.fileDropBlocked() {
		e.setMessage("Finish the current editor operation before dropping files.", true)
		return true
	}
	for _, file := range files {
		if err := file.Check(); err != nil {
			e.setMessage(err.Error(), true)
			return true
		}
	}
	if len(e.docs)+len(files) > windowDocumentLimit {
		e.setMessage(tooManyDocuments, true)
		return true
	}
	for _, file := range files {
		if err := e.openFileReference(file); err != nil {
			e.setMessage(err.Error(), true)
			break
		}
	}
	return true
}
