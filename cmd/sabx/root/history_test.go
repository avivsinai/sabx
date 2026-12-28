package root

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/avivsinai/sabx/internal/cobraext"
	"github.com/avivsinai/sabx/internal/output"
	"github.com/avivsinai/sabx/internal/sabapi"
)

func TestHistoryListFailedShowsOnlyFailedItemsWithReason(t *testing.T) {
	// Like SABnzbd, the server reads failed_only and ignores unknown parameters.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slots := []map[string]any{{
			"nzo_id": "bad", "name": "Bad", "status": "Failed", "completed": 1793039228,
			"fail_message": "Unpacking failed, disk full",
			"stage_log": []map[string]any{
				{"name": "Source", "actions": []string{"https://indexer.example/api?t=get&apikey=secret"}},
				{"name": "Unpack", "actions": []string{"disk full"}},
			},
		}}
		if r.URL.Query().Get("failed_only") != "1" {
			slots = append(slots, map[string]any{"nzo_id": "good", "name": "Good", "status": "Completed"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"history": map[string]any{"slots": slots}})
	}))
	defer server.Close()
	client, err := sabapi.NewClient(server.URL, "apikey")
	if err != nil {
		t.Fatal(err)
	}

	for _, asJSON := range []bool{false, true} {
		var out bytes.Buffer
		cmd := historyListCmd()
		cmd.SetArgs([]string{"--failed"})
		app := &cobraext.App{Client: client, Printer: &output.Printer{JSON: asJSON, Out: &out, Err: io.Discard}}
		if err := cmd.ExecuteContext(cobraext.WithApp(context.Background(), app)); err != nil {
			t.Fatal(err)
		}

		got := out.String()
		if strings.Contains(got, "good") {
			t.Errorf("json=%v: --failed listed a completed item:\n%s", asJSON, got)
		}
		if !strings.Contains(got, "Unpacking failed, disk full") {
			t.Errorf("json=%v: failure reason is missing:\n%s", asJSON, got)
		}
		if asJSON && !strings.Contains(got, `"name": "Unpack"`) {
			t.Errorf("stage name is missing:\n%s", got)
		}
		if strings.Contains(got, "apikey=secret") {
			t.Errorf("json=%v: the indexer API key in the source URL is printed:\n%s", asJSON, got)
		}
	}
}

// newSABHistory serves mode=history with the rules of SABnzbd: 10 entries
// without a limit, filters before the limit, and status true for any id. It
// holds 11 failed entries (f0 to f10), then 2 completed ones (c0 and c1).
func newSABHistory() (http.HandlerFunc, map[string]string) {
	var ids []string
	state := map[string]string{} // status, "archived", or absent
	for i := range 11 {
		ids = append(ids, "f"+strconv.Itoa(i))
		state[ids[i]] = "Failed"
	}
	for _, id := range []string{"c0", "c1"} {
		ids = append(ids, id)
		state[id] = "Completed"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		for _, id := range strings.Split(q.Get("value"), ",") {
			if state[id] == "" {
				continue
			}
			switch {
			case q.Get("name") == "mark_as_completed":
				state[id] = "Completed"
			case q.Get("archive") == "0":
				delete(state, id)
			default:
				state[id] = "archived"
			}
		}
		if q.Get("name") != "" {
			_, _ = io.WriteString(w, `{"status":true}`)
			return
		}
		slots := []map[string]string{}
		for _, id := range ids {
			status := state[id]
			if (status == "archived") != (q.Get("archive") == "1") || status == "" ||
				q.Has("status") && q.Get("status") != status ||
				q.Has("nzo_ids") && !slices.Contains(strings.Split(q.Get("nzo_ids"), ","), id) {
				continue
			}
			slots = append(slots, map[string]string{"nzo_id": id, "status": status})
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit == 0 {
			limit = 10
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"history": map[string]any{"noofslots": len(slots), "slots": slots[:min(limit, len(slots))]}})
	}, state
}

func TestHistoryListCountsEntriesPastTheServerLimit(t *testing.T) {
	sab, _ := newSABHistory()
	if out := runQueueCmd(t, sab, historyListCmd(), "--completed"); !strings.Contains(out, "\n2 history entries\n") {
		t.Errorf("--completed does not list the 2 completed entries after 11 failed ones:\n%s", out)
	}
	if out := runQueueCmd(t, sab, historyListCmd()); !strings.Contains(out, "\n10 of 13 history entries") {
		t.Errorf("the list does not say that it shows 10 of 13 entries:\n%s", out)
	}
}

func TestHistoryChangesReportUnknownIDs(t *testing.T) {
	for _, tc := range []struct {
		args    string
		wantOut string // in the receipt; empty for no receipt
		status  string // of f0 after the command
	}{
		{args: "delete nope", status: "Failed"},
		{args: "delete f0 nope", wantOut: "Deleted f0 from", status: "archived"},
		{args: "mark-completed nope", status: "Failed"},
		{args: "mark-completed f0 nope", wantOut: "Marked f0 as completed", status: "Completed"},
	} {
		sab, state := newSABHistory()
		out, err := runCmd(t, sab, historyCmd(), strings.Fields(tc.args)...)
		if err == nil || !strings.Contains(err.Error(), "nope") {
			t.Errorf("%s: error = %v, want one that names the unknown id", tc.args, err)
		}
		if (out == "") != (tc.wantOut == "") || !strings.Contains(out, tc.wantOut) || strings.Contains(out, "nope") {
			t.Errorf("%s: printed %q, want %q and not the unknown id", tc.args, out, tc.wantOut)
		}
		if state["f0"] != tc.status {
			t.Errorf("%s: f0 is %q, want %q", tc.args, state["f0"], tc.status)
		}
	}
}

func TestHistoryDeleteSaysWhatStaysInTheArchive(t *testing.T) {
	sab, state := newSABHistory()
	if out := runQueueCmd(t, sab, historyCmd(), "delete", "f0"); !strings.Contains(out, "archive") {
		t.Errorf("delete does not say that SABnzbd archives the entry: %q", out)
	}
	// An archived entry can still be deleted for good.
	out := runQueueCmd(t, sab, historyCmd(), "delete", "f0", "--permanent")
	if _, ok := state["f0"]; ok || out != "Permanently deleted f0\n" {
		t.Errorf("delete --permanent printed %q and left f0 as %q", out, state["f0"])
	}
}

func TestHistoryDeleteRefusesAnIDWithAll(t *testing.T) {
	for _, flag := range []string{"--all", "--failed"} {
		sab := func(http.ResponseWriter, *http.Request) { t.Errorf("%s with an id sent a request", flag) }
		if _, err := runCmd(t, sab, historyCmd(), "delete", "f0", flag); err == nil {
			t.Errorf("delete f0 %s succeeded", flag)
		}
	}
}

func TestHistoryDeleteFindsAnOldEntryWithoutTheIDFilter(t *testing.T) {
	sab, _ := newSABHistory()
	old := func(w http.ResponseWriter, r *http.Request) { // SABnzbd before 3.2.0
		q := r.URL.Query()
		q.Del("nzo_ids")
		r.URL.RawQuery = q.Encode()
		sab(w, r)
	}
	out, err := runCmd(t, old, historyCmd(), "delete", "c1", "nope")
	if !strings.HasPrefix(out, "Deleted c1 from") || err == nil || !strings.HasSuffix(err.Error(), ": nope") {
		t.Errorf("delete c1 nope printed %q, error %v", out, err)
	}
}
