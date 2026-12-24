package root

import (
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
