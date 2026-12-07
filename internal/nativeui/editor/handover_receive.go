package editor

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/peersend"
)

func (e *Editor) documentsProvider() peersend.Provider {
	return peersend.Provider{Receive: func(r peersend.Request, done func(peersend.Result)) {
		if e.handover == nil || e.handover.main {
			done(peersend.Result{Error: "This window cannot receive documents."})
			return
		}
		e.handover.receive(r, done)
	}}
}

type handoverAdopted struct {
	d           *Document
	created     bool
	historyLost bool
	stamp       string
}

func (h *documentHandover) receive(r peersend.Request, done func(peersend.Result)) {
	e := h.e
	if h.busy || e.closing || e.dialogOpen() {
		done(peersend.Result{Error: "Finish pending operations or close the dialog in Text Editor, then try again."})
		return
	}
	var request struct {
		RequestID string         `json:"requestId"`
		Documents []handoverItem `json:"documents"`
	}
	if json.Unmarshal(r.Raw, &request) != nil || request.RequestID != r.RequestID || validateHandover(request.Documents) != nil {
		done(peersend.Result{Error: "The document hand-over is invalid."})
		return
	}
	h.busy = true
	e.syncWindowButtons()
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	results := make([]handoverResult, len(request.Documents))
	adopted := make([]handoverAdopted, len(request.Documents))
	finish := func(keepErr error) {
		var first *Document
		for i, got := range adopted {
			if got.d == nil {
				continue
			}
			present := e.docByUID(got.d.UID) == got.d
			exact := present && stamp(got.d) == got.stamp && !got.d.Busy()
			if !got.created && !exact {
				results[i].OK, results[i].HistoryLost = false, false
				results[i].Error = "The open destination tab changed. The source keeps the document."
			}
			if got.created {
				if !exact || got.d.Dirty() && (keepErr != nil || e.sessionKeeping() && !e.SessionKept(got.d)) {
					results[i].OK, results[i].HistoryLost = false, false
					results[i].Error = "Its unsaved text could not be kept safely. The source keeps the document."
					// Only a new untouched tab can be removed. A pre-existing
					// tab, or anything changed while keeping, always survives.
					if exact {
						e.drop(got.d)
					}
				}
				got.d.frozen = false
			}
			if results[i].OK && first == nil {
				first = got.d
			}
		}
		cancel()
		h.busy = false
		if first != nil {
			e.activate(first)
		}
		e.syncWindowButtons()
		e.refresh()
		done(peersend.Result{OK: true, Outcome: "opened", Items: encodeHandoverResults(results)})
	}
	keep := func() {
		need := false
		for _, got := range adopted {
			need = need || got.created && got.d != nil && got.d.Dirty()
		}
		if !need {
			finish(nil)
			return
		}
		s := sessionOf(e)
		if s == nil || s.phase == "off" || s.phase == "unavailable" || s.phase == "closed" || s.phase == "ready" && !s.enabled() {
			finish(nil)
			return
		}
		if s.phase != "ready" || s.closing {
			finish(errors.New("The editor session is still restoring."))
			return
		}
		s.save(true, finish)
	}
	var next func(int)
	next = func(index int) {
		if index == len(request.Documents) {
			keep()
			return
		}
		item := request.Documents[index]
		results[index].ID = item.ID
		if e.closing || e.dialogOpen() || ctx.Err() != nil {
			results[index].Error = "The editor is busy. The document stays in the source."
			next(index + 1)
			return
		}
		h.adopt(ctx, item, func(got handoverAdopted, err error) {
			if err != nil {
				message := []rune(err.Error())
				if len(message) > 280 {
					message = message[:280]
				}
				results[index].Error = string(message)
			} else {
				adopted[index] = got
				results[index].OK, results[index].HistoryLost = true, got.historyLost
			}
			next(index + 1)
		})
	}
	next(0)
}

type handoverPath struct {
	d    *Document
	path string
}

func (h *documentHandover) canonical(ctx context.Context, path string) (string, error) {
	var result struct {
		Key string `json:"key"`
	}
	err := h.call(ctx, "POST", "/api/file-editor/local", map[string]any{"action": "canonical-path", "path": path}, &result)
	if err == nil && result.Key == "" {
		err = errors.New("The local file identity could not be checked.")
	}
	return result.Key, err
}

// adopt resolves local identities through the ordinary engine route. It
// rechecks the tab list on the UI thread after that asynchronous lookup, so
// an intervening Open, Close or Save As cannot replace a different document.
func (h *documentHandover) adopt(ctx context.Context, item handoverItem, done func(handoverAdopted, error)) {
	e := h.e
	if item.Kind == "untitled" {
		h.open(ctx, item, done)
		return
	}
	paths := []handoverPath{}
	for _, d := range e.docs {
		if !d.Untitled && d.Kind == "local" {
			paths = append(paths, handoverPath{d: d, path: d.Path})
		}
	}
	go func() {
		key, err := h.canonical(ctx, item.Path)
		var existing *Document
		for _, row := range paths {
			if err != nil {
				break
			}
			var other string
			other, err = h.canonical(ctx, row.path)
			if other == key && err == nil {
				existing = row.d
				break
			}
		}
		e.post(func() {
			if err != nil {
				done(handoverAdopted{}, err)
				return
			}
			current := []handoverPath{}
			for _, d := range e.docs {
				if !d.Untitled && d.Kind == "local" {
					current = append(current, handoverPath{d: d, path: d.Path})
				}
			}
			same := len(current) == len(paths)
			if same {
				for i := range current {
					same = same && current[i] == paths[i]
				}
			}
			if !same {
				h.adopt(ctx, item, done)
				return
			}
			if e.closing || e.dialogOpen() || ctx.Err() != nil {
				done(handoverAdopted{}, errors.New("The editor is busy. The document stays in the source."))
				return
			}
			if existing != nil {
				if item.Dirty || existing.Loading || existing.frozen || existing.Busy() {
					done(handoverAdopted{}, errors.New("That file is already open in this editor."))
					return
				}
				done(handoverAdopted{d: existing, historyLost: handoverHasHistory(item), stamp: stamp(existing)}, nil)
				return
			}
			h.open(ctx, item, done)
		})
	}()
}

// normalizeHandoverFile mirrors the ordinary text import's line-ending
// detection. Mixed endings cannot be reconstructed from normalized strings.
func normalizeHandoverFile(text string) (string, string) {
	crlf := strings.Count(text, "\r\n")
	rest := strings.ReplaceAll(text, "\r\n", "")
	cr, lf := strings.Count(rest, "\r"), strings.Count(rest, "\n")
	eol, kinds := "LF", 0
	if crlf > 0 {
		eol, kinds = "CRLF", kinds+1
	}
	if cr > 0 {
		eol, kinds = "CR", kinds+1
	}
	if lf > 0 {
		eol, kinds = "LF", kinds+1
	}
	if kinds > 1 {
		eol = "Mixed"
	}
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), eol
}

func (h *documentHandover) open(ctx context.Context, item handoverItem, done func(handoverAdopted, error)) {
	e := h.e
	if e.closing || e.dialogOpen() || ctx.Err() != nil || len(e.docs) >= handoverTabLimit {
		done(handoverAdopted{}, errors.New("Close a tab or finish the pending editor operation first."))
		return
	}
	d := newDocument(e.backend, e.post, e.refresh)
	d.onEdit = func(line, removed, inserted, from, to, length int64) {
		e.find.edited(d, line, removed, inserted, from, to, length)
	}
	d.Path, d.Kind, d.Source = item.Path, "local", "Local computer"
	if item.Kind == "untitled" {
		d.Path, d.Kind, d.Source, d.Untitled = item.Name, "localDraft", "Untitled", true
	}
	d.ID = d.Kind + ":" + d.UID
	d.Language, d.frozen, d.Loading = item.Language, true, true
	e.add(d)
	// Capture the new identity on the UI thread. The worker never reads
	// live editor fields or applies changes to an existing destination tab.
	identity := d.identity()
	go func() {
		lease, lost, err := h.prepare(ctx, identity, item)
		e.post(func() {
			d.Lease = lease
			fail := func(err error) {
				if e.docByUID(d.UID) == d {
					e.drop(d)
				}
				done(handoverAdopted{}, err)
			}
			if err != nil {
				fail(err)
				return
			}
			d.adoptContext(lease, ctx, func(err error) {
				if err != nil {
					fail(err)
					return
				}
				if item.Format != nil {
					d.Format = *item.Format
				}
				d.Language = item.Language
				if e.closing || e.dialogOpen() || ctx.Err() != nil || d.Dirty() != item.Dirty {
					fail(errors.New("The document could not be carried exactly. The source keeps it."))
					return
				}
				done(handoverAdopted{d: d, created: true, historyLost: lost, stamp: stamp(d)}, nil)
			})
		})
	}()
}

// prepare uses existing local reads and bounded buffer promotion. No file
// is written, no source lease crosses processes and no credentials travel.
func (h *documentHandover) prepare(ctx context.Context, id Identity, item handoverItem) (uint64, bool, error) {
	history := handoverHasHistory(item)
	if item.Kind == "file" && !item.Dirty && !history {
		lease, err := h.e.backend.Open(ctx, id, "", nil)
		return lease, false, err
	}
	saved, hash := "", ""
	format := Format{Encoding: "UTF-8", EOL: "LF"}
	if item.SavedFormat != nil {
		format = *item.SavedFormat
	} else if item.Format != nil {
		format = *item.Format
	}
	if item.Kind == "file" {
		var file struct {
			Content  string `json:"content"`
			Hash     string `json:"hash"`
			Encoding string `json:"encoding"`
			BOM      bool   `json:"bom"`
		}
		err := h.call(ctx, "POST", "/api/file-editor/local", map[string]any{"action": "read-text", "path": item.Path}, &file)
		saved, format.EOL = normalizeHandoverFile(file.Content)
		format.Encoding, format.BOM, hash = file.Encoding, file.BOM, file.Hash
		if err != nil || hash != item.Hash || !handoverFormat(format) {
			if !item.Dirty {
				lease, openErr := h.e.backend.Open(ctx, id, "", nil)
				return lease, history, openErr
			}
			return 0, false, errors.New("The local file changed or could not be read exactly. Its unsaved document stays in the source.")
		}
		if item.Dirty && (item.SavedFormat == nil || format != *item.SavedFormat) {
			return 0, false, errors.New("The local file format changed. Its unsaved document stays in the source.")
		}
	}
	content := saved
	if item.Kind == "untitled" || item.Dirty {
		content = item.Text
	}
	snapshot := DocSnapshot{ID: id.ID, UID: id.UID, Path: id.Path, Source: id.Source, Binding: id.Binding, Hash: hash, Encoding: format.Encoding, BOM: format.BOM, EOL: format.EOL, SavedEncoding: format.Encoding, SavedBOM: format.BOM, SavedEOL: format.EOL, Original: saved, Saved: saved, Content: content, Dirty: item.Dirty, Undo: item.Undo, Redo: item.Redo, Untitled: id.Untitled, Language: item.Language, EditRevision: 1}
	var result struct {
		Lease uint64 `json:"lease"`
	}
	body := map[string]any{"document": snapshot, "lease": uint64(0)}
	promote := func(ctx context.Context, lease uint64) error {
		body["lease"] = lease
		return h.e.backend.Views(ctx, "POST", "/buffers/promote", body, &result)
	}
	err := promote(ctx, 0)
	var refusal *engine.Error
	if err != nil && !errors.As(err, &refusal) {
		// A fresh promotion allocates lease 1. Replay against that lease
		// first; an unprocessed request has no such lease and returns 409.
		if ctx.Err() == nil {
			err = promote(ctx, 1)
			if errors.As(err, &refusal) && refusal.Status == 409 {
				err = promote(ctx, 0)
				if err != nil && ctx.Err() == nil {
					// The original may have finished between the two requests.
					err = promote(ctx, 1)
				}
			}
		}
		if err != nil {
			// Verify ownership and binding before releasing any buffer.
			// Reconciliation with lease 1 can never allocate a new one.
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if promote(cleanup, 1) == nil && result.Lease == 1 {
				_ = h.e.backend.Release(cleanup, id.UID, result.Lease)
			}
			cancel()
		}
	}
	if err != nil {
		return 0, false, err
	}
	if result.Lease == 0 {
		return 0, false, errors.New("The editor did not confirm its new document buffer.")
	}
	return result.Lease, false, nil
}
