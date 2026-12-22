package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"networktoolkit/internal/model"
)

// FTP connections are reconstructed by the existing client for each operation.
// Keep only the endpoint identity on the document. The password and any
// credential authorization are supplied afresh by the owning main renderer.
type editorFTPEndpoint struct {
	host, security, username, fingerprint, credentialID string
	port                                                int
}

func diskFTPConnection(details *remoteBrowserRequest) (remoteBrowserRequest, editorFTPEndpoint, error) {
	if details == nil || details.Protocol != "ftp" || details.Host == "" ||
		len(details.Host) > 253 || len(details.Password) > 4096 || len(details.Username) > 4096 ||
		len(details.Fingerprint) > 256 || len(details.CredentialID) > 128 ||
		details.SessionID != "" || details.ConnectionID != "" || details.KeyPath != "" ||
		details.PrivateKey != "" || details.Passphrase != "" || details.Content != "" {
		return remoteBrowserRequest{}, editorFTPEndpoint{}, errors.New("invalid FTP editor connection")
	}
	r := *details
	r.Host = strings.TrimSpace(r.Host)
	if r.Security == "" {
		r.Security = "explicit"
	}
	if r.Port == 0 {
		r.Port = 21
		if r.Security == "implicit" {
			r.Port = 990
		}
	}
	if r.Port < 1 || r.Port > 65535 || r.Security != "plain" && r.Security != "explicit" && r.Security != "implicit" {
		return remoteBrowserRequest{}, editorFTPEndpoint{}, errors.New("invalid FTP endpoint settings")
	}
	endpoint := editorFTPEndpoint{r.Host, r.Security, r.Username, r.Fingerprint, r.CredentialID, r.Port}
	return r, endpoint, nil
}

// Large editor files have no fixed size ceiling. Use the size from a fresh
// stat as the streaming budget. A negative budget represents an empty file.
func reportedDownloadLimit(result model.Result) (int64, error) {
	data, _ := result.Data.(map[string]any)
	raw, err := json.Marshal(data["sizeBytes"])
	var size int64
	if err != nil || string(raw) == "null" || json.Unmarshal(raw, &size) != nil || size < 0 {
		return 0, errors.New("the server did not provide a valid file size")
	}
	if size == 0 {
		return -1, nil
	}
	return size, nil
}

func (m *editorViewRegistry) diskRemoteOperation(ctx context.Context, g *editorDocumentGrant, d *editorDiskDocument, details *remoteBrowserRequest, operation remoteBrowserRequest) (model.Result, error) {
	if operation.Action == "download" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Hour)
		defer cancel()
		// Disk-backed SFTP downloads have their own stat and streaming checks.
		// Mark them as temporary without imposing a fixed document size limit.
		if d.ftp == nil {
			operation.downloadLimit = 1<<63 - 1
		} else {
			probe := operation
			probe.Action = "stat"
			probe.LocalPath = ""
			info, err := m.diskRemoteOperation(ctx, g, d, details, probe)
			if err != nil {
				return model.Result{}, err
			}
			operation.downloadLimit, err = reportedDownloadLimit(info)
			if err != nil {
				return model.Result{}, err
			}
		}
	}
	if d.ftp == nil {
		if g.valid == nil || !g.valid() {
			return model.Result{}, errEditorLease
		}
		return g.run(ctx, operation)
	}
	r, endpoint, err := diskFTPConnection(details)
	if err != nil {
		return model.Result{}, err
	}
	if endpoint != *d.ftp {
		return model.Result{}, errors.New("the FTP connection changed; reopen this file before editing it")
	}
	r.Action, r.Path, r.LocalPath = operation.Action, operation.Path, operation.LocalPath
	r.Overwrite, r.StagedUpload = operation.Overwrite, false
	r.downloadLimit = operation.downloadLimit
	return m.app.runRemoteBrowserOperation(ctx, r)
}
