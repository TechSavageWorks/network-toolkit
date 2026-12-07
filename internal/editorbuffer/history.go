package editorbuffer

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

// TransferSnapshot is a bounded copy for an independent editor engine.
// History is either complete or explicitly omitted; it is never truncated.
type TransferSnapshot struct {
	Metadata    Metadata `json:"metadata"`
	Content     string   `json:"content"`
	Undo        []string `json:"undo,omitempty"`
	Redo        []string `json:"redo,omitempty"`
	HistoryLost bool     `json:"historyLost,omitempty"`
}

// BoundedSnapshot reads immutable roots while holding the buffer alive. It
// refuses a stale revision and checks all sizes before allocating text. The
// native editor uses the same text/history budget as page-held handovers;
// a large buffer continues through the connected-window lease protocol.
func (b *Buffer) BoundedSnapshot(ctx context.Context, revision uint64, maxBytes, maxEntries int, history bool) (TransferSnapshot, error) {
	b.lifetime.RLock()
	defer b.lifetime.RUnlock()
	b.mu.RLock()
	if b.closed || b.binary || b.revision != revision || maxBytes < 0 || maxEntries < 0 {
		err := ErrRevision
		if b.closed {
			err = ErrClosed
		} else if b.binary {
			err = ErrBinary
		}
		b.mu.RUnlock()
		return TransferSnapshot{}, err
	}
	root, meta := b.root, b.metadataLocked()
	if size(root).bytes > int64(maxBytes) {
		b.mu.RUnlock()
		return TransferSnapshot{}, errors.New("the document is too large to carry to an independent editor")
	}
	hasHistory := len(b.undo) > 0 || len(b.redo) > 0
	carry := history && len(b.undo) <= maxEntries && len(b.redo) <= maxEntries
	bytes := size(root).bytes
	if carry {
		for _, list := range [][]*node{b.undo, b.redo} {
			for _, entry := range list {
				bytes += size(entry).bytes
				if bytes > int64(maxBytes) {
					carry = false
					break
				}
			}
			if !carry {
				break
			}
		}
	}
	var undo, redo []*node
	if carry {
		undo, redo = append([]*node(nil), b.undo...), append([]*node(nil), b.redo...)
	}
	b.mu.RUnlock()
	read := func(root *node) (string, error) {
		var text strings.Builder
		text.Grow(int(size(root).bytes))
		snapshot := Snapshot{b: b, root: root}
		err := snapshot.WriteTo(ctx, &text)
		return text.String(), err
	}
	out := TransferSnapshot{Metadata: meta, HistoryLost: hasHistory && !carry}
	var err error
	if out.Content, err = read(root); err != nil {
		return TransferSnapshot{}, err
	}
	for index, list := range [][]*node{undo, redo} {
		for _, entry := range list {
			text, err := read(entry)
			if err != nil {
				return TransferSnapshot{}, err
			}
			if index == 0 {
				out.Undo = append(out.Undo, text)
			} else {
				out.Redo = append(out.Redo, text)
			}
		}
	}
	return out, nil
}

// FromHistory migrates a bounded renderer checkpoint without changing the
// order of undo/redo operations. Identical text shares its immutable root.
func FromHistory(ctx context.Context, dir string, revision uint64, content, saved string, undo, redo []string) (*Buffer, error) {
	b, err := empty(dir)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			b.Close()
		}
	}()
	roots := map[string]*node{"": nil}
	load := func(text string) (*node, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if root, present := roots[text]; present {
			return root, nil
		}
		if !utf8.ValidString(text) || strings.ContainsAny(text, "\x00\r") {
			return nil, errors.New("editor history contains invalid normalized text")
		}
		root, err := b.append([]byte(text))
		if err != nil {
			return nil, err
		}
		roots[text] = root
		return root, nil
	}
	b.root, err = load(content)
	if err != nil {
		return nil, err
	}
	b.saved, err = load(saved)
	if err != nil {
		return nil, err
	}
	for _, item := range undo {
		root, err := load(item)
		if err != nil {
			return nil, err
		}
		b.undo = append(b.undo, root)
	}
	for _, item := range redo {
		root, err := load(item)
		if err != nil {
			return nil, err
		}
		b.redo = append(b.redo, root)
	}
	b.revision = max(1, revision)
	ok = true
	return b, nil
}
