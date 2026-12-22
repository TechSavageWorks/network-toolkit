package diag

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"networktoolkit/internal/model"
)

func TestReportRedactsBeforeEvents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/next?code=fixture-code#fragment-value", http.StatusFound)
			return
		}
		if r.URL.Query().Get("code") != "fixture-code" {
			t.Error("redirect did not receive the original query")
		}
		w.Header().Set("Location", "https://fixture-user:fixture-password@example.invalid/target?resume=fixture-resume")
	}))
	defer server.Close()
	var events []model.Event
	out, err := httpCheck(context.Background(), model.Request{Target: server.URL + "/?secret=fixture-initial", Options: map[string]any{}}, func(e model.Event) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	if len(events) < 2 {
		t.Fatal("missing redirect history")
	}
	b, err := json.Marshal([]any{out, events})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"fixture-initial", "fixture-code", "fragment-value", "fixture-password", "fixture-resume", "fixture-user"} {
		if bytes.Contains(b, []byte(v)) {
			t.Fatalf("report contained %s", v)
		}
	}
}

func TestDirectoryAndDownloadBudgets(t *testing.T) {
	var sink listingSink
	if _, e := sink.Write([]byte("file\r\n")); e != nil {
		t.Fatal(e)
	}
	if _, e := sink.Write(bytes.Repeat([]byte("a"), 16385)); !errors.Is(e, errListingLimit) {
		t.Fatal("unbounded line")
	}
	sink = listingSink{}
	if _, e := sink.Write([]byte(strings.Repeat("z\n", 10001))); !errors.Is(e, errListingLimit) {
		t.Fatal("unbounded entries")
	}
	var dst bytes.Buffer
	w := &limitedDownload{dst: &dst, left: 4}
	if _, err := w.Write([]byte("1234")); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Write([]byte("5")); err == nil || n != 0 || dst.String() != "1234" {
		t.Fatal("wrote beyond limit")
	}
}

func TestTemporaryDownloadReservations(t *testing.T) {
	dir := t.TempDir()
	var output bytes.Buffer
	for i := 0; i < cap(temporaryDownloads); i++ {
		b, err := beginTemporaryDownload(dir, &output, 1)
		if err != nil {
			t.Fatal(err)
		}
		defer b.release()
		if _, err := b.Write([]byte{0}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Write([]byte{0}); err == nil {
			t.Fatal("accepted extra byte")
		}
	}
	if _, err := beginTemporaryDownload(dir, &output, 1); err == nil {
		t.Fatal("expected a limit across simultaneous temporary downloads")
	}
}
