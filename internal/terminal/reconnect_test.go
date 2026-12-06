package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReconnectRetainsIdentitySettingsAndResolvesCredentials(t *testing.T) {
	for _, kind := range []string{"password", "key", "keyboard", "telnet", "serial"} {
		t.Run(kind, func(t *testing.T) {
			requests := make(chan ConnectRequest, 4)
			transports := make(chan *fakeTerminal, 4)
			opener := func(_ context.Context, req ConnectRequest, cb transportCallbacks) (transport, error) {
				requests <- cloneConnectRequest(req)
				f := newFakeTerminal(false)
				transports <- f
				cb.Output([]byte("retained console output\r\n"))
				return f, nil
			}
			m := testManager(t, opener)
			m.openers["serial"] = opener
			req := terminalRequest()
			req.SSHCompatibility, req.TimeoutMs, req.Port = "legacy", 17000, 2222
			switch kind {
			case "password":
				req.CredentialID = "credential-fixture-password"
			case "key":
				req.AuthMethod, req.Password = "key", ""
				req.CredentialID = "credential-fixture-key"
				req.PrivateKey, req.Passphrase = "private-key-reconnect-canary", "passphrase-reconnect-canary"
			case "keyboard":
				req.AuthMethod, req.Password = "keyboard", ""
			case "telnet":
				req.Type = "telnet"
			case "serial":
				req.Type, req.SerialPort, req.BaudRate = "serial", "COM7", 115200
				if runtime.GOOS != "windows" {
					req.SerialPort = "/dev/ttyUSB7"
				}
				req.DataBits, req.StopBits, req.Parity, req.FlowControl = 7, "2", "even", "none"
			}
			m.SetCredentialResolver(func(_ context.Context, safe ConnectRequest) (ConnectRequest, error) {
				if safe.Password != "" || safe.PrivateKey != "" || safe.Passphrase != "" {
					t.Error("credential resolver received retained authentication")
				}
				safe.AuthMethod, safe.Password, safe.PrivateKey, safe.Passphrase = req.AuthMethod, req.Password, req.PrivateKey, req.Passphrase
				return safe, nil
			})
			info, err := m.Connect(req)
			if err != nil {
				t.Fatal(err)
			}
			awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" })
			original, first := <-requests, <-transports
			m.mu.Lock()
			retainedRequest := m.sessions[info.ID].request
			m.mu.Unlock()
			if retainedRequest.Password != "" || retainedRequest.PrivateKey != "" || retainedRequest.Passphrase != "" {
				t.Fatal("session retained plaintext authentication")
			}
			if err := m.Resize(info.ID, 132, 38); err != nil {
				t.Fatal(err)
			}
			original.Cols, original.Rows = 132, 38
			for attempt := 0; attempt < 2; attempt++ {
				if attempt == 1 {
					if err := m.Disconnect(info.ID); err != nil {
						t.Fatal(err)
					}
				}
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				next, err := m.Reconnect(ctx, info.ID)
				cancel()
				if err != nil {
					t.Fatal(err)
				}
				if next.ID != info.ID || next.CreatedAt != info.CreatedAt || len(m.List()) != 1 {
					t.Fatal("reconnect replaced the session or created another tab")
				}
				awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" })
				if got := <-requests; !reflect.DeepEqual(got, original) {
					t.Fatalf("%s reconnect did not preserve the exact connection request", kind)
				}
				<-transports
			}
			select {
			case <-first.closed:
			default:
				t.Fatal("old transport remained open after reconnect")
			}
			batch, err := m.Events(context.Background(), 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(batch)
			for _, secret := range []string{"fixture-secret", "private-key-reconnect-canary", "passphrase-reconnect-canary"} {
				if strings.Contains(string(raw), secret) {
					t.Fatal("reconnect credentials escaped into public session or event data")
				}
			}
			if !strings.Contains(string(raw), "Reconnecting using previous connection settings") {
				t.Fatal("reconnect status was not published")
			}
			m.mu.Lock()
			retained := m.sessions[info.ID]
			m.mu.Unlock()
			if err := m.Disconnect(info.ID); err != nil {
				t.Fatal(err)
			}
			if err := m.Remove(info.ID); err != nil {
				t.Fatal(err)
			}
			m.mu.Lock()
			cleared := reflect.DeepEqual(retained.request, ConnectRequest{})
			m.mu.Unlock()
			if !cleared {
				t.Fatal("removing the tab retained its reconnect credentials")
			}
		})
	}
}

func TestReconnectWithSizeOpensDisconnectedSessionAtCurrentPaneSize(t *testing.T) {
	requests := make(chan ConnectRequest, 3)
	m := testManager(t, func(_ context.Context, req ConnectRequest, _ transportCallbacks) (transport, error) {
		requests <- cloneConnectRequest(req)
		return newFakeTerminal(false), nil
	})
	req := terminalRequest()
	req.Type = "telnet"
	info, err := m.Connect(req)
	if err != nil {
		t.Fatal(err)
	}
	awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" })
	original := <-requests
	if err := m.Disconnect(info.ID); err != nil {
		t.Fatal(err)
	}
	awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "closed" })
	if err := m.Resize(info.ID, 132, 27); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("disconnected resize: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	next, err := m.ReconnectWithSize(ctx, info.ID, 132, 27)
	if err != nil {
		t.Fatal(err)
	}
	if next.ID != info.ID || next.CreatedAt != info.CreatedAt || next.Cols != 132 || next.Rows != 27 {
		t.Fatalf("replacement session lost its identity or current geometry: %+v", next)
	}
	awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" })
	original.Cols, original.Rows = 132, 27
	if got := <-requests; !reflect.DeepEqual(got, original) {
		t.Fatalf("replacement opener did not receive the same connection at the new size: %+v", got)
	}
	if _, err := m.Reconnect(ctx, info.ID); err != nil {
		t.Fatal(err)
	}
	awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" })
	if got := <-requests; !reflect.DeepEqual(got, original) {
		t.Fatalf("legacy reconnect did not retain the replacement size: %+v", got)
	}
}

func TestReconnectWithSizeRejectsInvalidDimensionsBeforeChangingSession(t *testing.T) {
	first := newFakeTerminal(false)
	m := testManager(t, func(context.Context, ConnectRequest, transportCallbacks) (transport, error) {
		return first, nil
	})
	req := terminalRequest()
	req.CredentialID = "credential-size-fixture"
	m.SetCredentialResolver(func(context.Context, ConnectRequest) (ConnectRequest, error) {
		t.Error("invalid reconnect dimensions reached credential resolution")
		return ConnectRequest{}, ErrCredentialUnavailable
	})
	info, err := m.Connect(req)
	if err != nil {
		t.Fatal(err)
	}
	awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" })
	m.mu.Lock()
	original := m.sessions[info.ID]
	generation := original.generation
	m.mu.Unlock()
	for _, size := range [][2]int{{0, 0}, {0, 27}, {132, 0}, {1, 27}, {501, 27}, {132, 1}, {132, 301}} {
		if _, err := m.ReconnectWithSize(context.Background(), info.ID, size[0], size[1]); err == nil {
			t.Fatalf("invalid reconnect size %v was accepted", size)
		}
		m.mu.Lock()
		current := m.sessions[info.ID]
		unchanged := current == original && current.generation == generation && !current.reconnecting &&
			!current.disconnected && current.info.State == "connected" && current.info.Cols == info.Cols && current.info.Rows == info.Rows
		m.mu.Unlock()
		if !unchanged {
			t.Fatalf("invalid reconnect size %v changed the session", size)
		}
		select {
		case <-first.closed:
			t.Fatalf("invalid reconnect size %v closed the transport", size)
		default:
		}
	}
}

func TestReconnectWithSizeKeepsManualAuthenticationBoundary(t *testing.T) {
	first := newFakeTerminal(false)
	m := testManager(t, func(context.Context, ConnectRequest, transportCallbacks) (transport, error) {
		return first, nil
	})
	info, err := m.Connect(terminalRequest())
	if err != nil {
		t.Fatal(err)
	}
	awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" })
	if _, err := m.ReconnectWithSize(context.Background(), info.ID, 132, 27); !errors.Is(err, ErrAuthenticationRequired) {
		t.Fatalf("resized reconnect reused manual authentication: %v", err)
	}
	current := m.List()[0]
	if current.State != "connected" || current.Cols != info.Cols || current.Rows != info.Rows {
		t.Fatal("rejected authentication changed the old session or its size")
	}
	select {
	case <-first.closed:
		t.Fatal("rejected authentication closed the original transport")
	default:
	}
}

func TestReconnectCancellationAndDuplicateRequests(t *testing.T) {
	opening := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	m := testManager(t, func(ctx context.Context, _ ConnectRequest, _ transportCallbacks) (transport, error) {
		close(opening)
		<-ctx.Done()
		close(canceled)
		<-release
		return nil, ctx.Err()
	})
	defer close(release)
	req := terminalRequest()
	req.AuthMethod, req.Password = "keyboard", ""
	info, err := m.Connect(req)
	if err != nil {
		t.Fatal(err)
	}
	<-opening
	done := make(chan error, 1)
	go func() { _, err := m.Reconnect(context.Background(), info.ID); done <- err }()
	<-canceled
	if _, err := m.Reconnect(context.Background(), info.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("duplicate reconnect returned %v", err)
	}
	if err := m.Remove(info.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("removed a session while its reconnect was reserved: %v", err)
	}
	if err := m.Disconnect(info.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("disconnect did not cancel the pending reconnect: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("pending reconnect did not cancel promptly")
	}
}

func TestControlKeysDoNotRemoveOrCloseLocalSession(t *testing.T) {
	f := newFakeTerminal(false)
	m := testManager(t, func(context.Context, ConnectRequest, transportCallbacks) (transport, error) { return f, nil })
	info, err := m.Connect(terminalRequest())
	if err != nil {
		t.Fatal(err)
	}
	awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" })
	for _, code := range []byte{3, 4, 23, 26, 12, 18} {
		if err := m.Write(info.ID, []byte{code}); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-f.writes:
			if len(got) != 1 || got[0] != code {
				t.Fatal("control input was modified")
			}
		case <-time.After(time.Second):
			t.Fatal("control input did not reach the transport")
		}
		if sessions := m.List(); len(sessions) != 1 || sessions[0].State != "connected" {
			t.Fatal("a control key closed or removed the local session")
		}
	}
	// A device may itself end a shell. The tab/session record must still exist.
	f.done <- io.EOF
	awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "closed" })
	if sessions := m.List(); len(sessions) != 1 || sessions[0].ID != info.ID {
		t.Fatal("remote shell exit removed the retained session")
	}
}

func TestManagerCloseReleasesReconnectCredentials(t *testing.T) {
	m := testManager(t, func(context.Context, ConnectRequest, transportCallbacks) (transport, error) {
		return newFakeTerminal(false), nil
	})
	info, err := m.Connect(terminalRequest())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !reflect.DeepEqual(m.sessions[info.ID].request, ConnectRequest{}) {
		t.Fatal("closing the app retained reconnect authentication")
	}
}
