package root

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/avivsinai/sabx/internal/cobraext"
	"github.com/avivsinai/sabx/internal/output"
	"github.com/avivsinai/sabx/internal/sabapi"
)

func TestQueueItemMove(t *testing.T) {
	tests := []struct {
		args    string
		want    string
		wantErr bool
	}{
		{args: "C top", want: "CABD"},
		{args: "C up", want: "ACBD"},
		{args: "B down", want: "ACBD"},
		{args: "B bottom", want: "ACDB"},
		{args: "A to 2", want: "BCAD"},
		{args: "A up", want: "ABCD"},
		{args: "A to 9", want: "ABCD", wantErr: true},
		{args: "X top", want: "ABCD", wantErr: true},
	}

	for _, tc := range tests {
		queue := []string{"A", "B", "C", "D"}
		// Like SABnzbd, mode=switch answers position -1 for an unknown item, an
		// index outside the queue, and an item that is already in place.
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("mode") != "switch" {
				slots := []map[string]string{}
				for _, id := range queue {
					slots = append(slots, map[string]string{"nzo_id": id})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"queue": map[string]any{"slots": slots}})
				return
			}
			from := slices.Index(queue, q.Get("value"))
			to, err := strconv.Atoi(q.Get("value2"))
			if err != nil || from < 0 || to >= len(queue) || from == to {
				to = -1
			} else {
				queue = slices.Insert(slices.Delete(queue, from, from+1), to, q.Get("value"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]int{"position": to, "priority": 0}})
		}))
		client, err := sabapi.NewClient(server.URL, "apikey")
		if err != nil {
			t.Fatal(err)
		}

		cmd := queueItemMoveCmd()
		cmd.SetArgs(strings.Fields(tc.args))
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		app := &cobraext.App{Client: client, Printer: &output.Printer{Out: io.Discard, Err: io.Discard}}
		err = cmd.ExecuteContext(cobraext.WithApp(context.Background(), app))
		server.Close()

		if got := strings.Join(queue, ""); got != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("move %s: queue = %s, error = %v; want queue = %s, error = %v", tc.args, got, err, tc.want, tc.wantErr)
		}
	}
}

// runQueueCmd runs cmd against a SABnzbd stand-in and returns the text output.
func runQueueCmd(t *testing.T, sab http.HandlerFunc, cmd *cobra.Command, args ...string) string {
	t.Helper()
	out, err := runCmd(t, sab, cmd, args...)
	if err != nil {
		t.Fatalf("%s %v: %v", cmd.Name(), args, err)
	}
	return out
}

// runCmd is runQueueCmd for a command that can fail.
func runCmd(t *testing.T, sab http.HandlerFunc, cmd *cobra.Command, args ...string) (string, error) {
	t.Helper()
	server := httptest.NewServer(sab)
	defer server.Close()
	client, err := sabapi.NewClient(server.URL, "apikey")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	cmd.SetArgs(args)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	app := &cobraext.App{Client: client, Printer: &output.Printer{Out: &out, Err: io.Discard}}
	err = cmd.ExecuteContext(cobraext.WithApp(context.Background(), app))
	return out.String(), err
}

func TestDoneLeftColumnShowsTheDownloadedPart(t *testing.T) {
	// mb is the total size.
	sab := func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"queue":{"slots":[{"nzo_id":"A","filename":"job","mb":"10.00","mbleft":"4.00"}]}}`)
	}
	for _, cmd := range []*cobra.Command{queueListCmd(), statusCmd()} {
		if out := runQueueCmd(t, sab, cmd); !strings.Contains(out, " 6.00/4.00 ") {
			t.Errorf("%s: want 6.00/4.00 for a job of 10 MB with 4 MB left:\n%s", cmd.Name(), out)
		}
	}
}

func TestQueueItemPriorityAcceptsMinusOne(t *testing.T) {
	for args, want := range map[string]string{"queue item priority A -1": "-1", "queue item priority A -1 --json": "-1", "queue item priority A high": "1"} {
		var got string
		sab := func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query().Get("value2")
			_, _ = io.WriteString(w, `{"position":0}`)
		}
		root := &cobra.Command{Use: "sabx"}
		root.PersistentFlags().Bool("json", false, "")
		root.AddCommand(queueCmd())
		if _, err := runCmd(t, sab, root, strings.Fields(args)...); err != nil || got != want {
			t.Errorf("%s: sent priority %q, error = %v; want %q", args, got, err, want)
		}
	}
}

func TestQueuePurgeDeletesDataOnlyWithFlag(t *testing.T) {
	tests := []struct {
		args       []string
		wantQueued int
		wantData   int
	}{
		{args: []string{"--all"}, wantQueued: 0, wantData: 250},
		{args: []string{"--all", "--with-data"}, wantQueued: 0, wantData: 0},
		{args: []string{"--search", "job-24"}, wantQueued: 239, wantData: 250},
		{args: []string{"--search", "job-24", "--with-data"}, wantQueued: 239, wantData: 239},
		{args: []string{"--search", "no such job", "--with-data"}, wantQueued: 250, wantData: 250},
	}

	for _, tc := range tests {
		queued, data := map[string]bool{}, map[string]bool{}
		for i := range 250 {
			id := fmt.Sprintf("job-%d", i)
			queued[id], data[id] = true, true
		}
		// Like SABnzbd, name=purge ignores del_files and always deletes the data.
		sab := func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			var matched []string
			if q.Get("name") == "delete" {
				matched = strings.Split(q.Get("value"), ",")
			} else {
				for id := range queued {
					if strings.Contains(id, q.Get("search")) {
						matched = append(matched, id)
					}
				}
			}
			if q.Get("name") == "" {
				slots := []map[string]string{}
				for _, id := range matched {
					slots = append(slots, map[string]string{"nzo_id": id, "filename": id})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"queue": map[string]any{"slots": slots}})
				return
			}
			removed := 0
			for _, id := range matched {
				if !queued[id] {
					continue
				}
				removed++
				delete(queued, id)
				if q.Get("name") == "purge" || q.Get("del_files") == "1" {
					delete(data, id)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": removed > 0})
		}

		runQueueCmd(t, sab, queuePurgeCmd(), tc.args...)
		if len(queued) != tc.wantQueued || len(data) != tc.wantData {
			t.Errorf("purge %v: %d jobs queued, %d with data on disk; want %d and %d", tc.args, len(queued), len(data), tc.wantQueued, tc.wantData)
		}
	}
}

func TestQueuePurgeAcceptsJobsThatFinishBeforeTheDelete(t *testing.T) {
	sab := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") == "delete" {
			_, _ = io.WriteString(w, `{"status":false,"nzo_ids":[]}`)
			return
		}
		_, _ = io.WriteString(w, `{"queue":{"slots":[{"nzo_id":"A","filename":"job"}]}}`)
	}
	runQueueCmd(t, sab, queuePurgeCmd(), "--all")
}

func TestQueueSortSendsKeysSABnzbdAccepts(t *testing.T) {
	// SABnzbd ignores any other key and still answers status true.
	accepted := []string{"name", "size", "bytes", "avg_age", "remaining"}
	for _, criteria := range []string{"name", "age", "size", "eta"} {
		var key string
		runQueueCmd(t, func(w http.ResponseWriter, r *http.Request) {
			key = r.URL.Query().Get("sort")
			_, _ = io.WriteString(w, `{"status":true}`)
		}, queueSortCmd(), criteria)
		if !slices.Contains(accepted, key) {
			t.Errorf("sort %s sent sort=%q, want one of %v", criteria, key, accepted)
		}
	}
}

func TestQueueShowsTimeLeftAsETA(t *testing.T) {
	sab := func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"queue":{"slots":[{"nzo_id":"A","filename":"job","timeleft":"1:02:03"}]}}`)
	}
	if out := runQueueCmd(t, sab, queueListCmd()); !strings.Contains(out, "1:02:03") {
		t.Errorf("queue list does not show the time left:\n%s", out)
	}
	if out := runQueueCmd(t, sab, queueItemShowCmd(), "A"); !strings.Contains(out, "ETA: 1:02:03") {
		t.Errorf("queue item show does not show the time left:\n%s", out)
	}
}

func TestQueuePurgeAndSortPrintAReceipt(t *testing.T) {
	// B finishes between the read and the delete.
	sab := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("name") {
		case "delete":
			_, _ = io.WriteString(w, `{"status":true,"nzo_ids":["A"]}`)
		case "sort":
			_, _ = io.WriteString(w, `{"status":true}`)
		default:
			_, _ = io.WriteString(w, `{"queue":{"slots":[{"nzo_id":"A"},{"nzo_id":"B"}]}}`)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(sab))
	defer server.Close()
	client, err := sabapi.NewClient(server.URL, "apikey")
	if err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]string{
		"purge --all":     `{"deleted":["A"]}`,
		"sort eta --desc": `{"direction":"desc","sort":"eta"}`,
	} {
		var out, got bytes.Buffer
		cmd := queueCmd()
		cmd.SetArgs(strings.Fields(args))
		app := &cobraext.App{Client: client, Printer: &output.Printer{JSON: true, Out: &out, Err: io.Discard}}
		if err := cmd.ExecuteContext(cobraext.WithApp(context.Background(), app)); err != nil {
			t.Fatal(err)
		}
		if err := json.Compact(&got, out.Bytes()); err != nil || strings.TrimSpace(got.String()) != want {
			t.Errorf("queue %s --json printed %q, want %s", args, out.String(), want)
		}
	}
}

func TestQueuePurgePrintsAReceiptThenStops(t *testing.T) {
	// 150 ids make two delete requests; the second one refuses with a reason.
	calls := 0
	sab := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("name") {
		case "delete":
			calls++
			if calls == 2 {
				_, _ = w.Write([]byte(`{"status":false,"error":"cannot delete now"}`))
				return
			}
			deleted := make([]string, 100)
			for i := range 100 {
				deleted[i] = fmt.Sprintf("job-%d", i)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": true, "nzo_ids": deleted})
		default:
			slots := make([]map[string]string, 150)
			for i := range 150 {
				slots[i] = map[string]string{"nzo_id": fmt.Sprintf("job-%d", i), "filename": fmt.Sprintf("job-%d", i)}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"queue": map[string]any{"slots": slots}})
		}
	}

	var out bytes.Buffer
	server := httptest.NewServer(http.HandlerFunc(sab))
	defer server.Close()
	client, err := sabapi.NewClient(server.URL, "apikey")
	if err != nil {
		t.Fatal(err)
	}
	cmd := queuePurgeCmd()
	cmd.SetArgs([]string{"--all"})
	app := &cobraext.App{Client: client, Printer: &output.Printer{JSON: true, Out: &out, Err: io.Discard}}
	if err := cmd.ExecuteContext(cobraext.WithApp(context.Background(), app)); err == nil {
		t.Fatal("purge that stopped midway must exit non-zero")
	}
	var receipt struct {
		Deleted []string `json:"deleted"`
		Error   string   `json:"error"`
	}
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatalf("purge receipt is not valid JSON: %v\n%s", err, out.String())
	}
	if len(receipt.Deleted) != 100 || receipt.Deleted[0] != "job-0" || receipt.Deleted[99] != "job-99" {
		t.Errorf("receipt deleted = %d ids, want the first 100", len(receipt.Deleted))
	}
	if receipt.Error == "" {
		t.Error("receipt does not name the error")
	}
}

func TestQueuePurgeSaysItemOnce(t *testing.T) {
	sab := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") == "delete" {
			_, _ = w.Write([]byte(`{"status":true,"nzo_ids":["A"]}`))
			return
		}
		_, _ = w.Write([]byte(`{"queue":{"slots":[{"nzo_id":"A","filename":"job"}]}}`))
	}
	if out := runQueueCmd(t, sab, queuePurgeCmd(), "--all"); out != "Deleted 1 item\n" {
		t.Errorf("single-item purge printed %q, want \"Deleted 1 item\"", out)
	}
}
