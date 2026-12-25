package auth

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFileStoreIgnoresHeldKeychainLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(envBackend, "file")
	t.Setenv(envFileDir, filepath.Join(t.TempDir(), "secrets"))
	t.Setenv(envPassphrase, "test-pass")

	lockPath, err := keychainLockPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := os.Create(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- SaveAPIKey("default", "http://example.com", "value", WithAllowFileFallback(true))
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("SaveAPIKey: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the file store waits for the Keychain lock of another process")
	}
}
