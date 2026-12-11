package terminal

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLiveTabOnlyQueuesLiteralDraftAndHT(t *testing.T) {
	conn := newFakeTerminal(false)
	output := make(chan func([]byte), 1)
	m := testManager(t, func(_ context.Context, _ ConnectRequest, io transportCallbacks) (transport, error) {
		output <- io.Output
		return conn, nil
	})
	info, err := m.Connect(terminalRequest())
	if err != nil {
		t.Fatal(err)
	}
	writeScreen := <-output
	writeScreen([]byte("fixture@host:~$ "))
	info = awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.State == "connected" && s.LastOutputSeq != 0 })
	targets := m.AutomationTargets()
	if len(targets) != 1 {
		t.Fatal("missing fixture target")
	}
	good := LiveTabRequest{Generation: targets[0].Generation, OutputSeq: info.LastOutputSeq, BytesSent: info.BytesSent, Prefix: "sha256su"}
	for _, prefix := range []string{"", " ", "one\ntwo", "one\rtwo", "one\ttwo", "one\x1btwo", "a\x03", "a\x7f", "one;two", "a\x00", "λ", strings.Repeat("a", 129)} {
		bad := good
		bad.Prefix = prefix
		if err := m.LiveTab(info.ID, bad); err == nil {
			t.Fatalf("accepted invalid prefix %q", prefix)
		}
	}
	for _, wrong := range []LiveTabRequest{
		{Generation: good.Generation + 1, OutputSeq: good.OutputSeq, BytesSent: good.BytesSent, Prefix: good.Prefix},
		{Generation: good.Generation, OutputSeq: good.OutputSeq + 1, BytesSent: good.BytesSent, Prefix: good.Prefix},
		{Generation: good.Generation, OutputSeq: good.OutputSeq, BytesSent: good.BytesSent + 1, Prefix: good.Prefix},
	} {
		if err := m.LiveTab(info.ID, wrong); !errors.Is(err, ErrLiveTabChanged) {
			t.Fatalf("stale transport/input accepted: %v", err)
		}
	}
	sub, err := m.AutomationSubscribe(info.ID, good.Generation)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.LiveTab(info.ID, good); !errors.Is(err, ErrBusy) {
		t.Fatalf("overlapped automation: %v", err)
	}
	sub.Close()
	select {
	case b := <-conn.writes:
		t.Fatalf("refusal wrote bytes: %q", b)
	default:
	}
	if err := m.LiveTab(info.ID, good); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-conn.writes:
		if !bytes.Equal(b, []byte("\x1b[200~sha256su\x1b[201~\t")) || bytes.ContainsAny(b, "\r\n") {
			t.Fatalf("bad wire packet: %q", b)
		}
	case <-time.After(time.Second):
		t.Fatal("no input")
	}
	info = awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.BytesSent == uint64(len("\x1b[200~sha256su\x1b[201~\t")) })
	if !info.LiveTabPending {
		t.Fatal("missing shared staged state")
	}
	if err := m.AutomationWrite(info.ID, good.Generation, []byte("\r")); !errors.Is(err, ErrLiveTabStaged) {
		t.Fatalf("automation could append Enter: %v", err)
	}
	if err := m.WritePager(info.ID, []byte("\r")); !errors.Is(err, ErrLiveTabStaged) {
		t.Fatalf("pager could append Enter: %v", err)
	}
	good.BytesSent = info.BytesSent
	if err := m.LiveTab(info.ID, good); !errors.Is(err, ErrLiveTabStaged) {
		t.Fatalf("second request was not refused: %v", err)
	}
	clear := LiveTabRequest{Generation: good.Generation, OutputSeq: info.LastOutputSeq, BytesSent: info.BytesSent, Clear: true}
	if err := m.LiveTab(info.ID, clear); !errors.Is(err, ErrLiveTabChanged) {
		t.Fatalf("released without a newer observed prompt: %v", err)
	}
	// The fixture represents the user clearing the line manually. Releasing
	// the app's guard is an engine operation, not an extra shell keystroke.
	writeScreen([]byte("\rfixture@host:~$ "))
	info = awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.LastOutputSeq > clear.OutputSeq })
	clear.OutputSeq = info.LastOutputSeq
	if err := m.LiveTab(info.ID, clear); err != nil {
		t.Fatal(err)
	}
	info, _ = m.Get(info.ID)
	if info.LiveTabPending {
		t.Fatal("guard not cleared")
	}
	select {
	case b := <-conn.writes:
		t.Fatalf("unexpected second write: %q", b)
	default:
	}
}
