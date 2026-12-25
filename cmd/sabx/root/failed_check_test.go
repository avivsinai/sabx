package root

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/avivsinai/sabx/internal/cobraext"
	"github.com/avivsinai/sabx/internal/output"
	"github.com/avivsinai/sabx/internal/sabapi"
)

func TestFailedCheckIsPrintedAndReturned(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mode") == "version" { // SABnzbd answers this without a valid key
			_, _ = io.WriteString(w, `{"version":"5.1.3"}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":false,"error":"refused by the test"}`)
	}))
	defer server.Close()
	client, err := sabapi.NewClient(server.URL, "apikey")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		cmd  *cobra.Command
		args []string
	}{
		{cmd: doctorCmd()},
		{cmd: notificationsCmd(), args: []string{"test", "email"}},
	} {
		var out bytes.Buffer
		tc.cmd.SetArgs(tc.args)
		tc.cmd.SetErr(io.Discard)
		tc.cmd.SilenceUsage = true
		app := &cobraext.App{Client: client, Printer: &output.Printer{JSON: true, Out: &out, Err: io.Discard}}
		err := tc.cmd.ExecuteContext(cobraext.WithApp(context.Background(), app))
		if err == nil || !strings.Contains(err.Error(), "refused by the test") {
			t.Errorf("%s: error = %v, want the refusal", tc.cmd.Name(), err)
		}
		if !strings.Contains(out.String(), "refused by the test") {
			t.Errorf("%s --json printed %q, want the refusal in it", tc.cmd.Name(), out.String())
		}
	}
}
