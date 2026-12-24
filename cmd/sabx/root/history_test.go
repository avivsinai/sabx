package root

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
