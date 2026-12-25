package top

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/avivsinai/sabx/internal/sabapi"
)

type handlerTransport http.HandlerFunc

func (h handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	h(w, r)
	return w.Result(), nil
}

func TestDashboardPollsOncePerIntervalAndShowsTheServerState(t *testing.T) {
	// The bubble has a fake clock: the 21 s pass without a real sleep. The
	// server is called in memory, because a socket would stop that clock.
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		requests := map[string]int{}
		sab := func(w http.ResponseWriter, r *http.Request) {
			mode := r.URL.Query().Get("mode")
			mu.Lock()
			requests[mode]++
			mu.Unlock()
			_, _ = io.WriteString(w, map[string]string{
				"queue":   `{"queue":{"version":"5.1.3","paused":true,"kbpersec":"1234.00","speedlimit":"50","speedlimit_abs":"5242880","slots":[]}}`,
				"status":  `{"status":{"version":"5.1.3","paused":true,"speedlimit":"50","speedlimit_abs":"5242880"}}`,
				"history": `{"history":{"slots":[]}}`,
			}[mode])
		}
		client, err := sabapi.NewClient("http://sab.invalid", "apikey", sabapi.WithHTTPClient(&http.Client{Transport: handlerTransport(sab)}))
		if err != nil {
			t.Fatal(err)
		}

		p := tea.NewProgram(model{ctx: t.Context(), client: client, historyLimit: 15},
			tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignalHandler())
		go func() {
			time.Sleep(21 * time.Second)
			p.Quit()
		}()
		final, err := p.Run()
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(refreshInterval) // the pending tick must end before the bubble does

		if want := map[string]int{"queue": 11, "history": 11}; !maps.Equal(requests, want) {
			t.Errorf("requests in 21 s = %v, want %v", requests, want)
		}
		if want := "paused=true speed=1234.00KB/s limit=5120.00KB/s"; !strings.Contains(final.View(), want) {
			t.Errorf("view does not show %q:\n%s", want, final.View())
		}
	})
}
