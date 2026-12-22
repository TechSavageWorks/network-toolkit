package main

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"networktoolkit/internal/desktop"
	"networktoolkit/internal/terminal"

	"golang.org/x/crypto/ssh"
)

// Owner request (v1.21.101): a password can be saved for an SSH destination
// before the server was ever reached. The destination is then saved without a
// pinned host key, still only after the native approval, and the first
// connection verifies the host key through known hosts and its trust prompt.
func TestCredentialSavedBeforeTheServerWasReached(t *testing.T) {
	a := credentialTestApplication(t)
	var shown []desktop.CredentialDestinationConfirmation
	a.confirmCredentialDestination = func(_ context.Context, p desktop.CredentialDestinationConfirmation) (bool, error) {
		shown = append(shown, p)
		return true, nil
	}
	body := `{"name":"Core switch","username":"operator","kind":"password","secret":"fixture-only-private-secret","bindings":[{"protocol":"ssh","host":"switch.example","port":22,"username":"operator"}]}`
	result := requestApp(a, http.MethodPost, "/api/credentials", body, true)
	if result.Code != 200 || strings.Contains(result.Body.String(), "fixture-only-private-secret") {
		t.Fatalf("saving before the first connection failed: %d %s", result.Code, result.Body.String())
	}
	if len(shown) != 1 || shown[0].Fingerprint != "" || shown[0].Host != "switch.example" {
		t.Fatalf("native approval not asked once for the unpinned destination: %#v", shown)
	}
	entries := a.credentials.list()
	if len(entries) != 1 || len(entries[0].Bindings) != 1 || entries[0].Bindings[0].Fingerprint != "" {
		t.Fatalf("destination not saved unpinned: %#v", entries)
	}
	id := entries[0].ID

	// First use requires an explicit vault approval callback in the SSH handshake.
	resolved, err := a.resolveTerminalCredential(context.Background(), terminal.ConnectRequest{Type: "ssh", Host: "switch.example", Port: 22, Username: "operator", CredentialID: id})
	if err != nil || resolved.Password != "fixture-only-private-secret" || resolved.ExpectedHostFingerprint != "" || resolved.SaveHostFingerprint == nil {
		t.Fatalf("unpinned destination did not resolve for its first connection: %v %q", err, resolved.ExpectedHostFingerprint)
	}
	// Still bound to the exact destination and user.
	for _, r := range []terminal.ConnectRequest{
		{Type: "ssh", Host: "evil.example", Port: 22, Username: "operator", CredentialID: id},
		{Type: "ssh", Host: "switch.example", Port: 2222, Username: "operator", CredentialID: id},
		{Type: "ssh", Host: "switch.example", Port: 22, Username: "root", CredentialID: id},
	} {
		if _, err := a.resolveTerminalCredential(context.Background(), r); err == nil {
			t.Fatalf("unpinned credential used for another destination: %#v", r)
		}
	}

	// An approved first use pins the verified fingerprint in the vault.
	browse := remoteBrowserRequest{Protocol: "sftp", Host: "switch.example", Port: 22, Username: "operator", CredentialID: id, Action: "connect", Fingerprint: "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"}
	first := browse
	first.Fingerprint = ""
	if got, err := a.resolveRemoteCredential(context.Background(), first); err == nil || got.Password != "" {
		t.Fatal("unverified destination received a saved credential")
	}
	got, err := a.resolveRemoteCredential(context.Background(), browse)
	if err != nil || got.Fingerprint != browse.Fingerprint || got.Password != "fixture-only-private-secret" {
		t.Fatal("first-use approval failed", err)
	}
	if len(shown) != 2 || shown[1].Fingerprint != browse.Fingerprint {
		t.Fatal("expected explicit first-use confirmation")
	}
	got, err = a.resolveRemoteCredential(context.Background(), first)
	if err != nil || got.Fingerprint != browse.Fingerprint {
		t.Fatal("lost the vault pin", err)
	}
	if err := resolved.SaveHostFingerprint(fixtureBinding().Fingerprint); err == nil {
		t.Fatal("stale approval replaced a verified pin")
	}
	// A declined approval saves nothing, also for an unpinned destination.
	a.confirmCredentialDestination = func(context.Context, desktop.CredentialDestinationConfirmation) (bool, error) { return false, nil }
	declined := `{"name":"Edge","username":"operator","kind":"password","secret":"other-fixture-secret","bindings":[{"protocol":"ssh","host":"edge.example","port":22,"username":"operator"}]}`
	if result := requestApp(a, http.MethodPost, "/api/credentials", declined, true); result.Code == 200 || len(a.credentials.list()) != 1 {
		t.Fatalf("declined unpinned destination was saved: %d", result.Code)
	}
}

// Saving never contacts the server, but a host key the user already trusted
// (known hosts) still pins the destination.
func TestCredentialKnownHostIsStillPinned(t *testing.T) {
	a := credentialTestApplication(t)
	key := knownHostFixtureKey(t)
	writeKnownHostFixture(t, filepath.Dir(a.dataPath), knownHostFixtureEntry("switch.example:22", key))
	body := `{"name":"Core switch","username":"operator","kind":"password","secret":"fixture-only-private-secret","bindings":[{"protocol":"ssh","host":"switch.example","port":22,"username":"operator"}]}`
	if result := requestApp(a, http.MethodPost, "/api/credentials", body, true); result.Code != 200 {
		t.Fatalf("save failed: %d %s", result.Code, result.Body.String())
	}
	entries := a.credentials.list()
	if len(entries) != 1 || entries[0].Bindings[0].Fingerprint != ssh.FingerprintSHA256(key) {
		t.Fatalf("known host not pinned: %#v", entries)
	}
}

// Owner decision (v1.21.102): a saved password signs in to Telnet, but only
// for a Telnet destination approved on its own, and never an SSH key.
func TestCredentialTelnetSignIn(t *testing.T) {
	a := credentialTestApplication(t)
	var shown []desktop.CredentialDestinationConfirmation
	a.confirmCredentialDestination = func(_ context.Context, p desktop.CredentialDestinationConfirmation) (bool, error) {
		shown = append(shown, p)
		return true, nil
	}
	body := `{"name":"Lab switch","username":"operator","kind":"password","secret":"fixture-telnet-secret","bindings":[{"protocol":"telnet","host":"switch.example","username":"operator"}]}`
	result := requestApp(a, http.MethodPost, "/api/credentials", body, true)
	if result.Code != 200 || len(shown) != 1 || shown[0].Protocol != "telnet" || shown[0].Port != 23 {
		t.Fatalf("Telnet destination not saved behind its approval: %d %s %#v", result.Code, result.Body.String(), shown)
	}
	id := a.credentials.list()[0].ID
	telnet := terminal.ConnectRequest{Type: "telnet", Host: "switch.example", Port: 23, Username: "operator", CredentialID: id}
	resolved, err := a.resolveTerminalCredential(context.Background(), telnet)
	if err != nil || resolved.Password != "fixture-telnet-secret" || resolved.AuthMethod != "password" {
		t.Fatalf("Telnet sign-in did not resolve: %v", err)
	}
	if resolved, err := a.resolveTerminalCredential(context.Background(), terminal.ConnectRequest{Type: "telnet", Host: "switch.example", Username: "operator", CredentialID: id}); err != nil || resolved.Password == "" {
		t.Fatalf("default Telnet port not matched: %v", err)
	}
	for _, r := range []terminal.ConnectRequest{
		{Type: "ssh", Host: "switch.example", Port: 23, Username: "operator", CredentialID: id},
		{Type: "ssh", Host: "switch.example", Port: 22, Username: "operator", CredentialID: id},
		{Type: "telnet", Host: "other.example", Port: 23, Username: "operator", CredentialID: id},
		{Type: "telnet", Host: "switch.example", Port: 2323, Username: "operator", CredentialID: id},
		{Type: "telnet", Host: "switch.example", Port: 23, Username: "admin", CredentialID: id},
		{Type: "telnet", Host: "switch.example", Port: 23, Username: "operator", CredentialID: id, Password: "typed"},
		{Type: "serial", SerialPort: "COM3", CredentialID: id},
	} {
		if _, err := a.resolveTerminalCredential(context.Background(), r); err == nil {
			t.Fatalf("Telnet credential used outside its destination: %#v", r)
		}
	}
	// An SSH-approved password is not a Telnet one.
	ssh := fixtureCredential(t, a, fixtureBinding())
	if _, err := a.resolveTerminalCredential(context.Background(), terminal.ConnectRequest{Type: "telnet", Host: "switch.example", Port: 22, Username: "operator", CredentialID: ssh.ID}); err == nil {
		t.Fatal("an SSH destination authorized a Telnet sign-in")
	}
	// An SSH key never signs in to Telnet, and Telnet takes no pin.
	key, err := a.credentials.put(credentialRecord{Name: "Key", Username: "operator", Kind: "ssh-key", Secret: `{"privateKey":"fixture"}`, Bindings: []credentialBinding{{Protocol: "telnet", Host: "switch.example", Port: 23, Username: "operator"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.resolveTerminalCredential(context.Background(), terminal.ConnectRequest{Type: "telnet", Host: "switch.example", Port: 23, Username: "operator", CredentialID: key.ID}); err == nil {
		t.Fatal("an SSH key was sent as a Telnet password")
	}
	if _, err := normalizeCredentialBinding(credentialBinding{Protocol: "telnet", Host: "switch.example", Username: "operator", Fingerprint: fixtureBinding().Fingerprint}); err == nil {
		t.Fatal("a Telnet destination accepted a pin")
	}
}
