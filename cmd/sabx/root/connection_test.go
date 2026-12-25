package root

import (
	"log"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/99designs/keyring"
)

const silence = 10 * time.Minute

// silentLog makes keyring.Open hang: with Debug on, it logs before it opens a
// backend.
type silentLog struct{}

func (silentLog) Write(p []byte) (int, error) {
	time.Sleep(silence)
	return len(p), nil
}

func TestResolveConnectionStopsWaitingForKeyringOpen(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SABX_API_KEY", "")
	t.Setenv("SABX_KEYRING_BACKEND", "wincred") // never the real Keychain
	stdin, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	realStdin := os.Stdin
	os.Stdin = stdin
	defer func() {
		os.Stdin = realStdin
		_ = stdin.Close()
	}()
	baseURLFlag = "http://example.com"
	keyring.Debug = true
	logOutput := log.Writer()
	log.SetOutput(silentLog{})
	defer func() {
		baseURLFlag = ""
		keyring.Debug = false
		log.SetOutput(logOutput)
	}()

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		_, _, _, err := resolveConnection(nil)
		waited := time.Since(start)
		time.Sleep(silence)

		if waited > 5*time.Second {
			t.Errorf("resolveConnection waited %s for the keyring to open", waited)
		}
		if err == nil || !strings.Contains(err.Error(), "timed out") || strings.Contains(err.Error(), "not found") {
			t.Errorf("resolveConnection error = %v, want a timeout and not a missing key", err)
		}
	})
}
