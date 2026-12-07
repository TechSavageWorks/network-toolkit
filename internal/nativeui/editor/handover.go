package editor

// Independent-app document hand-over is editor-handover.js's protocol. It
// uses the same authenticated discovery, request and per-document result
// routes. A connected editor move still uses the existing buffer lease.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"networktoolkit/internal/editorpath"
	"networktoolkit/internal/nativeui/engine"
)

const (
	handoverTextLimit    = 8 << 20
	handoverTabLimit     = 12
	handoverHistoryLimit = 80
	// Match Classic's page-held boundary so either interface can receive.
	handoverUnits = 512 * 1024
	handoverLines = 4000
)

var handoverID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var handoverHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var handoverLanguage = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)

type handoverItem struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Path        string   `json:"path,omitempty"`
	Name        string   `json:"name,omitempty"`
	Hash        string   `json:"hash,omitempty"`
	Dirty       bool     `json:"dirty,omitempty"`
	Text        string   `json:"text,omitempty"`
	Format      *Format  `json:"format,omitempty"`
	SavedFormat *Format  `json:"savedFormat,omitempty"`
	Language    string   `json:"language,omitempty"`
	Undo        []string `json:"undo,omitempty"`
	Redo        []string `json:"redo,omitempty"`
}

type handoverResult struct {
	ID          string `json:"id"`
	OK          bool   `json:"ok"`
	Error       string `json:"error,omitempty"`
	HistoryLost bool   `json:"historyLost,omitempty"`
}

type handoverReply struct {
	Available  bool     `json:"available"`
	Name       string   `json:"name"`
	RequestID  string   `json:"requestId"`
	State      string   `json:"state"`
	Sent       []string `json:"sent"`
	Ineligible []struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	} `json:"ineligible"`
	Items   []handoverResult `json:"items"`
	Message string           `json:"message"`
}

type handoverSnapshot struct {
	Metadata    Metadata `json:"metadata"`
	Content     string   `json:"content"`
	Undo        []string `json:"undo"`
	Redo        []string `json:"redo"`
	HistoryLost bool     `json:"historyLost"`
}

type handoverCall func(context.Context, string, string, any, any) error

type documentHandover struct {
	e    *Editor
	call handoverCall
	main bool
	busy bool // touched only on the window thread; blocks close and a second move
	poll time.Duration
	wait time.Duration
}

func (e *Editor) enableHandover(call handoverCall, main bool) {
	e.handover = &documentHandover{e: e, call: call, main: main, poll: 300 * time.Millisecond, wait: 80 * time.Second}
}

func (e *Editor) handoverBusy() bool { return e.handover != nil && e.handover.busy }

func handoverFormat(f Format) bool {
	return (f.Encoding == "UTF-8" || f.Encoding == "UTF-16LE" || f.Encoding == "UTF-16BE") && (f.EOL == "LF" || f.EOL == "CRLF" || f.EOL == "CR")
}

func handoverSmall(m Metadata) bool { return m.Units <= handoverUnits && m.Lines <= handoverLines }

func handoverBytes(item handoverItem) int {
	n := len(item.Text)
	for _, list := range [][]string{item.Undo, item.Redo} {
		for _, text := range list {
			n += len(text)
		}
	}
	return n
}

func handoverHasHistory(item handoverItem) bool { return len(item.Undo) != 0 || len(item.Redo) != 0 }

// validateHandover checks the bounded native adapter as well as the engine's
// existing validation. No access binding, credentials or remote path can be
// manufactured from a received item.
func validateHandover(items []handoverItem) error {
	if len(items) == 0 || len(items) > handoverTabLimit {
		return errors.New("Hand over between 1 and 12 documents at a time.")
	}
	seen, bytes := map[string]bool{}, 0
	for _, item := range items {
		if !handoverID.MatchString(item.ID) || seen[item.ID] {
			return errors.New("A document identifier is invalid.")
		}
		seen[item.ID] = true
		if item.Language != "" && !handoverLanguage.MatchString(item.Language) {
			return errors.New("A document language is invalid.")
		}
		if len(item.Undo) > handoverHistoryLimit || len(item.Redo) > handoverHistoryLimit {
			return errors.New("A document's history is too large.")
		}
		bytes += handoverBytes(item)
		if bytes > handoverTextLimit {
			return errors.New("Documents and history exceed the 8 MiB hand-over limit.")
		}
		for _, list := range [][]string{{item.Text}, item.Undo, item.Redo} {
			for _, text := range list {
				if !utf8.ValidString(text) || strings.ContainsAny(text, "\x00\r") {
					return errors.New("A document cannot be carried exactly.")
				}
			}
		}
		switch item.Kind {
		case "file":
			if editorpath.CheckHandover(item.Path) != nil || !handoverHash.MatchString(item.Hash) || item.Name != "" {
				return errors.New("A local document's identity is invalid.")
			}
			if item.Dirty {
				if item.Format == nil || item.SavedFormat == nil || !handoverFormat(*item.Format) || !handoverFormat(*item.SavedFormat) {
					return errors.New("A document's format cannot be carried exactly.")
				}
			} else if item.Text != "" || item.Format != nil || item.SavedFormat != nil {
				return errors.New("A saved local file must reopen from disk.")
			}
		case "untitled":
			if item.Path != "" || item.Hash != "" || strings.TrimSpace(item.Name) == "" || utf8.RuneCountInString(item.Name) > 255 || strings.ContainsAny(item.Name, "/\\") || strings.ContainsFunc(item.Name, unicode.IsControl) || item.Format == nil || !handoverFormat(*item.Format) || item.SavedFormat != nil && !handoverFormat(*item.SavedFormat) {
				return errors.New("An untitled document cannot be carried exactly.")
			}
		default:
			return errors.New("Only local and untitled documents can be handed over.")
		}
	}
	return nil
}

// moveDocuments offers independent hand-over only for the two explicit
// whole-editor actions. Single tabs, empty Open separately, drag moves,
// connected children and standalone senders keep their existing lease path.
func (e *Editor) moveDocuments(list []*Document, destination string, all bool, done func(error)) {
	h := e.handover
	if all && destination == "new" && len(list) > 0 && h != nil && h.main {
		h.move(list, func(rest []*Document, err error) {
			if err != nil || len(rest) == 0 {
				done(err)
				return
			}
			e.win.move(rest, destination, done)
		})
		return
	}
	e.win.move(list, destination, done)
}

type handoverSource struct {
	d                          *Document // returned to the window thread; never read by the worker
	uid, stamp                 string
	lease                      uint64
	revision                   uint64
	kind, path, name, language string
	untitled, dirty, binary    bool
	format                     Format
}

// sourceItem reads a bounded immutable buffer snapshot while its tab is
// frozen. Saved files can reopen regardless of size; dirty large buffers,
// remote documents and unsupported formats remain connected to their engine.
func (h *documentHandover) sourceItem(ctx context.Context, s handoverSource, budget int) (handoverItem, bool, error) {
	item := handoverItem{ID: s.uid, Language: s.language}
	if s.binary || s.kind != "local" && s.kind != "localDraft" {
		return item, false, errors.New("This document needs its connected editor.")
	}
	var st Status
	if err := h.e.backend.Buffer(ctx, s.uid, Request{Lease: s.lease, Action: "status"}, &st); err != nil {
		return item, false, err
	}
	if st.Loading || st.Metadata.Revision != s.revision {
		return item, false, errors.New("The document changed during preparation.")
	}
	dirty := s.dirty || st.Metadata.Dirty || s.format != st.Format
	if s.untitled && s.kind == "localDraft" {
		item.Kind, item.Name, item.Dirty = "untitled", s.name, dirty
	} else if !s.untitled && handoverHash.MatchString(st.Hash) {
		if err := editorpath.CheckHandover(s.path); err != nil {
			return item, false, err
		}
		item.Kind, item.Path, item.Hash, item.Dirty = "file", s.path, st.Hash, dirty
	} else {
		return item, false, errors.New("The document has no unchanged local file to reopen.")
	}
	hasHistory := st.Metadata.CanUndo || st.Metadata.CanRedo
	if item.Kind == "untitled" || dirty {
		if !handoverFormat(s.format) || !handoverFormat(st.Format) || !handoverSmall(st.Metadata) {
			return item, false, errors.New("Its unsaved text or format needs a connected editor.")
		}
		format, saved := s.format, st.Format
		item.Format, item.SavedFormat = &format, &saved
	}
	if handoverSmall(st.Metadata) && handoverFormat(st.Format) && st.Metadata.Bytes <= int64(budget) {
		var snapshot handoverSnapshot
		if err := h.e.backend.Buffer(ctx, s.uid, Request{Lease: s.lease, Action: "handover-snapshot", Revision: s.revision, Limit: budget, Kind: "history"}, &snapshot); err != nil {
			return item, false, err
		}
		if snapshot.Metadata.Revision != s.revision {
			return item, false, errors.New("The document changed during preparation.")
		}
		if item.Kind == "untitled" || dirty {
			item.Text = snapshot.Content
		}
		item.Undo, item.Redo = snapshot.Undo, snapshot.Redo
		hasHistory = snapshot.HistoryLost
	} else if item.Kind == "untitled" || dirty {
		return item, false, errors.New("Its unsaved text exceeds the hand-over budget.")
	}
	if err := validateHandover([]handoverItem{item}); err != nil {
		return item, false, err
	}
	return item, hasHistory, nil
}

func (h *documentHandover) request(ctx context.Context, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	return h.call(ctx, method, "/api/peer-handover/"+path, body, out)
}

func (h *documentHandover) outcome(ctx context.Context, id string) (handoverReply, error) {
	ctx, cancel := context.WithTimeout(ctx, h.wait)
	defer cancel()
	for {
		var result handoverReply
		err := h.request(ctx, "GET", "result?requestId="+url.QueryEscape(id), nil, &result)
		if err == nil && result.RequestID != id {
			return result, errors.New("The Text Editor returned an unknown confirmation. The source keeps its documents.")
		}
		if err == nil && result.State != "queued" && result.State != "taken" {
			return result, nil
		}
		var refusal *engine.Error
		if errors.As(err, &refusal) && (refusal.Status == 400 || refusal.Status == 404) {
			return result, err
		}
		select {
		case <-ctx.Done():
			return result, errors.New("The Text Editor did not confirm the documents. They stay here; check it for copies.")
		case <-time.After(h.poll):
		}
	}
}

func validHandoverResults(sent []string, results []handoverResult) bool {
	if len(sent) == 0 || len(sent) != len(results) {
		return false
	}
	want := map[string]bool{}
	for _, id := range sent {
		if want[id] {
			return false
		}
		want[id] = true
	}
	for _, result := range results {
		if !want[result.ID] || result.OK && result.Error != "" || !result.OK && result.HistoryLost {
			return false
		}
		delete(want, result.ID)
	}
	return len(want) == 0
}

func (h *documentHandover) move(list []*Document, done func([]*Document, error)) {
	e := h.e
	if h.busy || e.closing || e.dialogOpen() {
		done(nil, errors.New("Finish pending editor operations before detaching."))
		return
	}
	if reason := e.canMove(list); reason != "" {
		done(nil, errors.New(reason))
		return
	}
	sources := make([]handoverSource, 0, len(list))
	for _, d := range list {
		sources = append(sources, handoverSource{d: d, uid: d.UID, stamp: stamp(d), lease: d.Lease, revision: d.Meta.Revision, kind: d.Kind, path: d.Path, name: d.Name(), language: d.Language, untitled: d.Untitled, dirty: d.Dirty(), binary: d.Binary, format: d.Format})
		d.frozen = true
	}
	h.busy = true
	e.syncWindowButtons()
	e.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		moved, stayed, noHistory := map[string]bool{}, map[string]bool{}, map[string]bool{}
		changed := map[string]Metadata{}
		note := ""
		var found handoverReply
		if err := h.request(ctx, "GET", "receiver", nil, &found); err == nil && found.Available {
			items := []handoverItem{}
			budget := handoverTextLimit
			for _, s := range sources {
				item, lost, err := h.sourceItem(ctx, s, budget)
				if err != nil {
					continue
				}
				items = append(items, item)
				budget -= handoverBytes(item)
				noHistory[item.ID] = lost
			}
			if len(items) > 0 {
				var started handoverReply
				if err := h.request(ctx, "POST", "start", map[string]any{"items": items}, &started); err != nil {
					for _, item := range items {
						stayed[item.ID] = true
					}
					note = "The Text Editor did not confirm the documents. They stay here; check it for copies. " + err.Error()
				} else {
					allowed := map[string]bool{}
					for _, item := range items {
						allowed[item.ID] = true
						stayed[item.ID] = true
					}
					for _, refused := range started.Ineligible {
						delete(stayed, refused.ID)
						delete(allowed, refused.ID)
					}
					valid := started.RequestID != "" && len(started.Sent) > 0
					seen := map[string]bool{}
					for _, id := range started.Sent {
						if !allowed[id] || seen[id] {
							valid = false
						}
						seen[id] = true
					}
					if valid {
						result, err := h.outcome(ctx, started.RequestID)
						if err == nil && result.State == "done" && validHandoverResults(started.Sent, result.Items) {
							for _, item := range result.Items {
								if item.OK {
									moved[item.ID] = true
									delete(stayed, item.ID)
									noHistory[item.ID] = noHistory[item.ID] || item.HistoryLost
								} else if note == "" && item.Error != "" {
									note = item.Error
								}
							}
						} else if err != nil {
							note = err.Error()
						} else {
							note = result.Message
						}
					}
				}
			}
		}
		for _, source := range sources {
			if moved[source.uid] {
				if err := h.releaseAcknowledged(ctx, source); err != nil {
					delete(moved, source.uid)
					stayed[source.uid] = true
					var status Status
					if h.e.backend.Buffer(ctx, source.uid, Request{Lease: source.lease, Action: "status"}, &status) == nil && status.Metadata.Revision > source.revision {
						changed[source.uid] = status.Metadata
					}
					note = "The source copy was kept. " + err.Error()
				}
			}
		}
		e.post(func() {
			rest, lost := []*Document{}, 0
			for _, s := range sources {
				d := s.d
				if e.docByUID(s.uid) != d {
					continue
				}
				d.frozen = false
				if meta, ok := changed[s.uid]; ok && meta.Revision > d.Meta.Revision {
					d.replaced(&meta, nil)
				}
				if moved[s.uid] {
					if noHistory[s.uid] {
						lost++
					}
					d.moved = true // The exact acknowledged buffer was already released.
					e.drop(d)
				} else if !stayed[s.uid] {
					rest = append(rest, d)
				}
			}
			h.busy = false
			if len(moved) > 0 || len(stayed) > 0 {
				summary := fmt.Sprintf("Moved %d document(s) to Text Editor; %d stay here.", len(moved), len(stayed))
				if lost > 0 {
					summary += fmt.Sprintf(" %d moved without undo history.", lost)
				}
				if note != "" {
					summary += " " + note
				}
				e.setMessage(summary, len(stayed) > 0)
				if e.win != nil {
					e.win.err = summary
				}
			}
			e.syncWindowButtons()
			e.refresh()
			done(rest, nil)
		})
	}()
}

// Check UI-only state on the window thread, then atomically release the
// captured engine revision. Older acknowledgements cannot close newer edits.
func (h *documentHandover) releaseAcknowledged(ctx context.Context, source handoverSource) error {
	valid := make(chan bool, 1)
	h.e.post(func() {
		d := source.d
		valid <- h.e.docByUID(source.uid) == d && d.frozen && !d.locked && !d.formatting && !d.Busy() && d.Lease == source.lease && stamp(d) == source.stamp
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ok := <-valid:
		if !ok {
			return errors.New("The document changed during transfer.")
		}
	}
	path := "/documents/" + url.PathEscape(source.uid) + "/release"
	body := map[string]uint64{"lease": source.lease, "expectedRevision": source.revision}
	err := h.e.backend.Views(ctx, "POST", path, body, nil)
	var refusal *engine.Error
	if err != nil && ctx.Err() == nil && !errors.As(err, &refusal) {
		err = h.e.backend.Views(ctx, "POST", path, body, nil)
	}
	return err
}

// encodeResults is shared by the native receiver and its parity fixtures.
func encodeHandoverResults(items []handoverResult) json.RawMessage {
	raw, _ := json.Marshal(items)
	return raw
}
