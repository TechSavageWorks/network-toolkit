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
	good := LiveTabRequest{Generation: targets[0].Generation, OutputSeq: info.LastOutputSeq, BytesSent: info.BytesSent, Prefix: "sha256su", Bracketed: true}
	for _, prefix := range []string{"", " ", "one\ntwo", "one\rtwo", "one\ttwo", "one\x1btwo", "a\x03", "a\x7f", "show ?", "a\x00", "λ", strings.Repeat("a", 257)} {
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

func TestLiveTabErasesOneUnchangedStageAndWaitsForFreshOutput(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(map[bool]string{false: "clean", true: "manual input"}[manual], func(t *testing.T) {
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
			packet := []byte("sha256su\t") // device CLIs: no bracketed paste
			expect := func(want []byte) {
				t.Helper()
				select {
				case b := <-conn.writes:
					if !bytes.Equal(b, want) || bytes.ContainsAny(b, "\r\n") {
						t.Fatalf("got %q, want only %q", b, want)
					}
				case <-time.After(time.Second):
					t.Fatalf("missing write %q", want)
				}
			}
			gen := m.AutomationTargets()[0].Generation
			stage := LiveTabRequest{Generation: gen, OutputSeq: info.LastOutputSeq, BytesSent: info.BytesSent, Prefix: "sha256su"}
			erase := LiveTabRequest{Generation: gen, OutputSeq: info.LastOutputSeq, BytesSent: info.BytesSent, Erase: true, EraseCount: len("sha256sum ")}
			if err := m.LiveTab(info.ID, erase); !errors.Is(err, ErrLiveTabChanged) {
				t.Fatalf("erased an unstaged line: %v", err)
			}
			if err := m.LiveTab(info.ID, stage); err != nil {
				t.Fatal(err)
			}
			expect(packet)
			info = awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.BytesSent == uint64(len(packet)) })
			erase.BytesSent = info.BytesSent
			if err := m.LiveTab(info.ID, erase); !errors.Is(err, ErrLiveTabChanged) {
				t.Fatalf("erase without fresh output: %v", err)
			}
			if manual {
				if err := m.Write(info.ID, []byte("x")); err != nil {
					t.Fatal(err)
				}
				expect([]byte("x"))
				info = awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.BytesSent > erase.BytesSent })
				erase.BytesSent = info.BytesSent
			}
			writeScreen([]byte("sha256sum "))
			info = awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.LastOutputSeq > erase.OutputSeq })
			erase.OutputSeq = info.LastOutputSeq
			if manual {
				if err := m.LiveTab(info.ID, erase); !errors.Is(err, ErrLiveTabChanged) {
					t.Fatalf("erased after manual input: %v", err)
				}
				return
			}
			for _, bad := range []LiveTabRequest{
				{Generation: gen, OutputSeq: erase.OutputSeq, BytesSent: erase.BytesSent, Erase: true, Prefix: "x"},
				{Generation: gen, OutputSeq: erase.OutputSeq, BytesSent: erase.BytesSent, Erase: true, Clear: true},
				{Generation: gen + 1, OutputSeq: erase.OutputSeq, BytesSent: erase.BytesSent, Erase: true},
				{Generation: gen, OutputSeq: erase.OutputSeq, BytesSent: erase.BytesSent, EraseCount: 3},
				{Generation: gen, OutputSeq: erase.OutputSeq, BytesSent: erase.BytesSent, Erase: true, EraseCount: maxLiveTabErase + 1},
			} {
				if m.LiveTab(info.ID, bad) == nil {
					t.Fatalf("accepted unsafe erase: %+v", bad)
				}
			}
			if err := m.LiveTab(info.ID, erase); err != nil {
				t.Fatal(err)
			}
			expect(bytes.Repeat([]byte{0x7f}, erase.EraseCount))
			info = awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.BytesSent == erase.BytesSent+uint64(erase.EraseCount) })
			clear := LiveTabRequest{Generation: gen, OutputSeq: info.LastOutputSeq, BytesSent: info.BytesSent, Clear: true}
			if err := m.LiveTab(info.ID, clear); !errors.Is(err, ErrLiveTabChanged) || !info.LiveTabPending {
				t.Fatalf("send guard released before the empty prompt: %v", err)
			}
			writeScreen([]byte("\rfixture@host:~$ \x1b[K"))
			info = awaitSession(t, m, info.ID, func(s SessionInfo) bool { return s.LastOutputSeq > clear.OutputSeq })
			erase.BytesSent, erase.OutputSeq = info.BytesSent, info.LastOutputSeq
			if err := m.LiveTab(info.ID, erase); !errors.Is(err, ErrLiveTabChanged) {
				t.Fatalf("sent a second erase for the same attempt: %v", err)
			}
			clear.OutputSeq = info.LastOutputSeq
			if err := m.LiveTab(info.ID, clear); err != nil {
				t.Fatal(err)
			}
			stage.OutputSeq, stage.BytesSent = info.LastOutputSeq, info.BytesSent
			if err := m.LiveTab(info.ID, stage); err != nil {
				t.Fatalf("next completion was blocked: %v", err)
			}
			expect(packet)
		})
	}
}
