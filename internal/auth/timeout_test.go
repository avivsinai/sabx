package auth

import (
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/99designs/keyring"
)

const silence = 10 * time.Minute

// silentKeyring answers only after a long time, like a keyring with an unlock
// prompt that nobody sees. The tests run it on the fake clock of synctest.
type silentKeyring struct {
	keyring.Keyring
}

func (silentKeyring) Get(string) (keyring.Item, error) {
	time.Sleep(silence)
	return keyring.Item{}, keyring.ErrKeyNotFound
}

func TestHeadlessLoadStopsWaitingForSilentKeyring(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CI", "true")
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

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		_, err := (&Store{kr: silentKeyring{}}).Load("default", "http://example.com")
		waited := time.Since(start)
		time.Sleep(silence)

		if !errors.Is(err, ErrKeyringTimeout) {
			t.Fatalf("Load error = %v, want ErrKeyringTimeout", err)
		}
		if waited > 5*time.Second {
			t.Errorf("Load waited %s for a prompt that nobody can answer", waited)
		}
		for _, hint := range []string{"another sabx process", "SABX_API_KEY"} {
			if !strings.Contains(err.Error(), hint) {
				t.Errorf("Load error %q does not mention %q", err, hint)
			}
		}
	})
}
