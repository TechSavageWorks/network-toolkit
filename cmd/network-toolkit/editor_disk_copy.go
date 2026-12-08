package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"networktoolkit/internal/editorbuffer"
)

// existingCopyDestination is a request for consent tied to existing bytes.
type existingCopyDestination struct{ hash string }

func (existingCopyDestination) Error() string { return "the copy destination already exists" }

// saveDiskCopy uses the authenticated buffer request's lease, but the local
// destination is intentionally not bound to that document (local or remote).
func (m *editorViewRegistry) saveDiskCopy(ctx context.Context, b *editorbuffer.Buffer, req editorDiskRequest) (any, error) {
	destination, err := absoluteExplorerPath(req.Path)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" && !validExplorerName(filepath.Base(destination)) {
		return nil, errors.New("choose a valid Windows filename")
	}
	s, err := b.Snapshot()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if s.Revision != req.Revision {
		return nil, editorbuffer.ErrRevision
	}
	release, err := m.reserveCopyDestination(destination)
	if err != nil {
		return nil, err
	}
	defer release()
	if _, err = writeEditorSnapshot(ctx, s, destination, "", req.Format, req.CopyIfHash != "", &req.CopyIfHash); err != nil {
		var existing existingCopyDestination
		if errors.As(err, &existing) {
			return map[string]any{"existingHash": existing.hash}, nil
		}
		return nil, err
	}
	return map[string]any{"path": destination}, nil
}

func (m *editorViewRegistry) reserveCopyDestination(destination string) (func(), error) {
	local := editorBinding{Kind: "local"}
	target := editorExplorerTarget{Binding: local, Path: destination}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.explorerConflictLocked(local, destination) {
		return nil, errors.New("a file operation is changing this path")
	}
	destInfo, _ := os.Stat(destination)
	for _, d := range m.documents {
		if !sameExplorerBinding(local, d.snapshot.Binding) {
			continue
		}
		if explorerTargetContains(target, local, d.snapshot.Path) || explorerTargetContains(target, local, d.filePath) {
			return nil, errors.New("choose a destination that is not open in the Text Editor")
		}
		if destInfo != nil {
			if info, err := os.Stat(d.snapshot.Path); err == nil && os.SameFile(destInfo, info) {
				return nil, errors.New("choose a destination that is not open in the Text Editor")
			}
		}
	}
	if m.explorerOperations == nil {
		m.explorerOperations = map[string][]editorExplorerTarget{}
	}
	id := randomHex(16)
	m.explorerOperations[id] = []editorExplorerTarget{target}
	return func() { m.mu.Lock(); delete(m.explorerOperations, id); m.mu.Unlock() }, nil
}
