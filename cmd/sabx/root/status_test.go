package root

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/avivsinai/sabx/internal/cobraext"
	"github.com/avivsinai/sabx/internal/output"
	"github.com/avivsinai/sabx/internal/sabapi"
)

func TestServerStateComesFromTheQueueReply(t *testing.T) {
	const (
		state      = `"version":"5.1.3","paused":true,"kbpersec":"1234.00","speedlimit":"50","speedlimit_abs":"5242880"`
		queue      = `{"queue":{` + state + `,"slots":[{"nzo_id":"A","status":"Paused"}]}}`
		stateText  = "paused=true speed=1234.00KB/s limit=5120.00KB/s"
		queueShort = `{"queue":{"slots":[]}}`
	)
	tests := []struct {
		name  string
		cmd   func() *cobra.Command
		args  string
		queue string
		modes string
		text  string // expected in the text output
		json  string // expected keys of the --json output
	}{
		{name: "status", cmd: statusCmd, queue: queue, modes: "queue", text: stateText,
			json: `{"paused":true,"speed_kbps":"1234.00","speed_limit":"50","status":{` + state + `}}`},
		{name: "speed status", cmd: speedCmd, args: "status", queue: queue, modes: "queue", text: stateText,
			json: `{"paused":true,"speed_kbps":"1234.00","limit_kbps":"5120.00","queue_paused":true,"queue_speed":"1234.00","queue_limit":"50"}`},
		{name: "whoami", cmd: whoamiCmd, queue: queue, modes: "queue", text: "(5.1.3) " + stateText,
			json: `{"version":"5.1.3","paused":true,"speed_kbps":"1234.00","speed_limit":"50"}`},
		{name: "doctor", cmd: doctorCmd, queue: queue, modes: "version queue", text: stateText,
			json: `{"version":"5.1.3","status":"` + stateText + `","queue_accessible":"slots=1"}`},
		{name: "queue list", cmd: queueCmd, args: "list", queue: queue, modes: "queue", text: stateText,
			json: `{"paused":true,"speed_kbps":"1234.00","limit_kbps":"5120.00"}`},
		{name: "no limit", cmd: speedCmd, args: "status", queue: `{"queue":{"paused":false,"kbpersec":"0.00","speedlimit":"0","speedlimit_abs":"0"}}`,
			modes: "queue", text: "paused=false speed=0.00KB/s limit=none", json: `{"paused":false,"limit_kbps":""}`},
		{name: "fields not in the reply", cmd: whoamiCmd, queue: queueShort, modes: "queue", text: "() paused=- speed=- limit=-",
			json: `{"paused":null,"speed_kbps":""}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var modes []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mode := r.URL.Query().Get("mode")
				modes = append(modes, mode)
				_, _ = io.WriteString(w, map[string]string{
					"queue":   tc.queue,
					"version": `{"version":"5.1.3"}`,
					// SABnzbd nests this reply, and it has no kbpersec.
					"status": `{"status":{"version":"5.1.3","paused":true,"speedlimit":"50","speedlimit_abs":"5242880"}}`,
				}[mode])
			}))
			defer server.Close()
			client, err := sabapi.NewClient(server.URL, "apikey")
			if err != nil {
				t.Fatal(err)
			}
			run := func(asJSON bool) string {
				modes = nil
				var out bytes.Buffer
				cmd := tc.cmd()
				cmd.SetArgs(strings.Fields(tc.args))
				app := &cobraext.App{Client: client, Printer: &output.Printer{JSON: asJSON, Out: &out, Err: io.Discard}}
				if err := cmd.ExecuteContext(cobraext.WithApp(context.Background(), app)); err != nil {
					t.Fatal(err)
				}
				if got := strings.Join(modes, " "); got != tc.modes {
					t.Errorf("requests = %q, want %q", got, tc.modes)
				}
				return out.String()
			}

			if got := run(false); !strings.Contains(got, tc.text) {
				t.Errorf("text output = %q, want %q in it", got, tc.text)
			}
			var got, want map[string]any
			if err := json.Unmarshal([]byte(run(true)), &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.json), &want); err != nil {
				t.Fatal(err)
			}
			for key := range want {
				if !reflect.DeepEqual(got[key], want[key]) {
					t.Errorf("--json %s = %v, want %v", key, got[key], want[key])
				}
			}
			// A queue slot has no paused field; its status tells that.
			for _, key := range []string{"queue_slots", "slots"} {
				slots, _ := got[key].([]any)
				for _, slot := range slots {
					if paused, ok := slot.(map[string]any)["paused"]; ok {
						t.Errorf("--json %s shows paused=%v for a paused item", key, paused)
					}
				}
			}
		})
	}
}
