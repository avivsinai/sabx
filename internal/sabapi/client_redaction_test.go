package sabapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientRedactsAPIKeyFromHTTPError(t *testing.T) {
	t.Helper()

	client, err := NewClient("http://127.0.0.1:0", "super-secret-key")
	if err != nil {
		t.Fatalf("NewClient returned error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, err = client.Version(ctx)
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	if strings.Contains(err.Error(), "super-secret-key") {
		t.Fatalf("error should redact API key, got: %v", err)
	}
}

func TestJobNamesHideTheURLOfAFetch(t *testing.T) {
	// SABnzbd names a job after its URL while it fetches the NZB, and in the
	// history when the fetch failed.
	const (
		api     = "https://indexer.example/api?t=get&id=1&apikey=secret"
		getnzb  = "https://user:secret@indexer.example/getnzb/1.nzb&i=2&r=secret"
		inPath  = "HTTP://indexer.example:8080/fetch/1/secret"
		reply   = `{"queue":{"slots":[{"filename":"%[1]s"}]},"history":{"slots":[{"name":"%[1]s"}]}}`
		cut     = "/***redacted***"
		release = "Some.Show.S01E01.1080p.WEB & More"
	)
	for name, want := range map[string]string{
		api:                                  "https://indexer.example" + cut,
		"Trying to fetch NZB from " + getnzb: "Trying to fetch NZB from https://indexer.example" + cut,
		"My Show - " + inPath:                "My Show - HTTP://indexer.example:8080" + cut,
		release:                              release,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, reply, name)
		}))
		defer server.Close()
		client, err := NewClient(server.URL, "apikey")
		if err != nil {
			t.Fatal(err)
		}
		queue, err := client.Queue(context.Background(), 0, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		history, err := client.History(context.Background(), false, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := queue.Slots[0].Filename; got != want {
			t.Errorf("queue name = %q, want %q", got, want)
		}
		if got := history.Slots[0].Name; got != want {
			t.Errorf("history name = %q, want %q", got, want)
		}
	}
}
