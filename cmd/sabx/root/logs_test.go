package root

import (
	"bytes"
	"context"
	"fmt"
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

func TestLogsShowLogLinesAndNotTheConfig(t *testing.T) {
	tests := []struct {
		name string
		cmd  *cobra.Command
		args string
		want string
	}{
		{name: "list", cmd: logsListCmd(), want: "line 1\nline 2\nline 3\n"},
		// Three lines arrive between two polls: all of them are shown.
		{name: "tail", cmd: logsTailCmd(), args: "--lines 2 --follow --interval 1ms", want: "line 2\nline 3\nline 4\nline 5\nline 6\n"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			polls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				polls++
				if polls == 3 {
					cancel()
					return
				}
				for i := 1; i <= 3*polls; i++ {
					_, _ = fmt.Fprintf(w, "line %d\n", i)
				}
				// SABnzbd appends its sabnzbd.ini to the log.
				_, _ = io.WriteString(w, "__version__ = 19\n__encoding__ = utf-8\n[misc]\nhost = 0.0.0.0\nport = 8080\n")
			}))
			defer server.Close()
			client, err := sabapi.NewClient(server.URL, "apikey")
			if err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer
			tc.cmd.SetArgs(strings.Fields(tc.args))
			tc.cmd.SetOut(io.Discard)
			tc.cmd.SetErr(io.Discard)
			app := &cobraext.App{Client: client, Printer: &output.Printer{Out: &out, Err: io.Discard}}
			if err := tc.cmd.ExecuteContext(cobraext.WithApp(ctx, app)); err != nil && ctx.Err() == nil {
				t.Fatal(err)
			}

			if got := out.String(); got != tc.want {
				t.Errorf("output = %q, want %q", got, tc.want)
			}
		})
	}
}
