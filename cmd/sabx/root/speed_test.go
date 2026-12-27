package root

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestNormalizeSpeedLimitInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input    string
		expected string
	}{
		{input: "50%", expected: "50%"},
		{input: "800K", expected: "819200"},
		{input: "1MiB/s", expected: "1048576"},
		{input: "4MB/s", expected: "4000000"},
		{input: "10Mbps", expected: "1250000"},
		{input: "10megabit/s", expected: "1250000"},
		{input: "2.5M", expected: "2621440"},
	}

	for _, tc := range tests {
		got, err := normalizeSpeedLimitInput(tc.input)
		if err != nil {
			t.Fatalf("normalizeSpeedLimitInput(%q) returned error: %v", tc.input, err)
		}
		if got != tc.expected {
			t.Errorf("normalizeSpeedLimitInput(%q) = %q, want %q", tc.input, got, tc.expected)
		}
	}
}

func TestNormalizeSpeedLimitInputError(t *testing.T) {
	t.Parallel()

	// SABnzbd reads 50 as a percentage, 150 as bytes, and 33.3% as no limit.
	for _, input := range []string{"500", "-5%", "0%", "33.3%", "150%", "50B/s"} {
		if got, err := normalizeSpeedLimitInput(input); err == nil {
			t.Errorf("normalizeSpeedLimitInput(%q) = %q, want an error", input, got)
		}
	}
}

func TestSpeedLimitPercentageNeedsAMaximumBandwidth(t *testing.T) {
	for _, tc := range []struct {
		maximum, wantSent, wantOut string
		wantErr                    bool
	}{
		{maximum: "", wantErr: true},
		{maximum: "10M", wantSent: "50%", wantOut: "Speed limit set to 50%\n"},
	} {
		// Like SABnzbd, the reply is a success also without a maximum.
		var sent string
		sab := func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("mode") == "get_config" {
				_, _ = io.WriteString(w, `{"config":{"misc":{"bandwidth_max":"`+tc.maximum+`"}}}`)
				return
			}
			sent = r.URL.Query().Get("value")
			_, _ = io.WriteString(w, `{"status":true}`)
		}
		out, err := runCmd(t, sab, speedLimitCmd(), "--rate", "50%")
		if (err != nil) != tc.wantErr || sent != tc.wantSent || out != tc.wantOut {
			t.Errorf("maximum %q: sent %q, output %q, error %v; want sent %q, output %q, error: %v", tc.maximum, sent, out, err, tc.wantSent, tc.wantOut, tc.wantErr)
		}
		if err != nil && !strings.Contains(err.Error(), "bandwidth_max") {
			t.Errorf("error %q does not name the missing setting", err)
		}
	}
}
