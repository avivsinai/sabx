package sabapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// fakeLogin is in two parts, because the secret scan flags a login in a URL.
const fakeLogin = "user:" + "secret"

func TestJobNamesHideTheURLOfAFetch(t *testing.T) {
	// SABnzbd names a job after its URL while it fetches the NZB, and in the
	// history when the fetch failed.
	const (
		api     = "https://indexer.example/api?t=get&id=1&apikey=secret"
		getnzb  = "https://" + fakeLogin + "@indexer.example/getnzb/1.nzb&i=2&r=secret"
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

func TestMessagesHideIndexerKeys(t *testing.T) {
	for message, want := range map[string]string{
		"Empty NZB file show.nzb [https://" + fakeLogin + "@indexer.example/api?t=get&apikey=secret]": "Empty NZB file show.nzb [https://indexer.example/***redacted***]",
		"Fetch of http://indexer.example:8080/fetch/secret failed; try again":                         "Fetch of http://indexer.example:8080/***redacted*** failed; try again",
		"Empty NZB file api?t=get&id=1&apikey=secret&x=2":                                             "Empty NZB file api?t=get&id=1&apikey=***redacted***&x=2",
		"Server news.example uses 8 of 20 connections":                                                "Server news.example uses 8 of 20 connections",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"warnings":[{"text":"%[1]s"}],"history":{"slots":[{"fail_message":"%[1]s"}]}}`, message)
		}))
		defer server.Close()
		client, err := NewClient(server.URL, "apikey")
		if err != nil {
			t.Fatal(err)
		}
		warnings, err := client.Warnings(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		history, err := client.History(context.Background(), false, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := warnings[0].Text; got != want {
			t.Errorf("warning = %q, want %q", got, want)
		}
		if got := history.Slots[0].FailMessage; got != want {
			t.Errorf("failure message = %q, want %q", got, want)
		}
	}
}

func TestConnectionErrorHidesTheSentValues(t *testing.T) {
	server := httptest.NewServer(nil)
	server.Close()
	client, err := NewClient(server.URL, "apikey")
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ConfigSet(context.Background(), "misc", "", url.Values{"keyword": {"email_pwd"}, "value": {"typed-secret"}})
	if err == nil || strings.Contains(err.Error(), "typed-secret") || !strings.Contains(err.Error(), server.URL) {
		t.Errorf("error = %v, want the server address and not the value", err)
	}
}
