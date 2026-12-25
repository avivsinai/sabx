package extensions

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDeriveSourceGitHubShorthand(t *testing.T) {
	name, repo, kind, err := deriveSource("owner/sabx-foo")
	if err != nil {
		t.Fatalf("deriveSource returned error: %v", err)
	}
	if kind != "git" {
		t.Fatalf("expected kind=git, got %q", kind)
	}
	if name != "foo" {
		t.Fatalf("expected name=foo, got %q", name)
	}
	if repo != "https://github.com/owner/sabx-foo.git" {
		t.Fatalf("expected repo to be github clone URL, got %q", repo)
	}
}

func TestDeriveSourceGitHubShorthandWithDotGit(t *testing.T) {
	name, repo, kind, err := deriveSource("owner/sabx-foo.git")
	if err != nil {
		t.Fatalf("deriveSource returned error: %v", err)
	}
	if kind != "git" {
		t.Fatalf("expected kind=git, got %q", kind)
	}
	if name != "foo" {
		t.Fatalf("expected name=foo, got %q", name)
	}
	if repo != "https://github.com/owner/sabx-foo.git" {
		t.Fatalf("expected repo to be github clone URL, got %q", repo)
	}
}

func TestDeriveSourceHTTPURL(t *testing.T) {
	name, repo, kind, err := deriveSource("https://github.com/owner/sabx-bar")
	if err != nil {
		t.Fatalf("deriveSource returned error: %v", err)
	}
	if kind != "git" {
		t.Fatalf("expected kind=git, got %q", kind)
	}
	if name != "bar" {
		t.Fatalf("expected name=bar, got %q", name)
	}
	if repo != "https://github.com/owner/sabx-bar" {
		t.Fatalf("expected repo to be preserved, got %q", repo)
	}
}

func TestDeriveSourceLocalPath(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "sabx-localext")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	name, repo, kind, err := deriveSource(srcDir)
	if err != nil {
		t.Fatalf("deriveSource returned error: %v", err)
	}
	if kind != "local" {
		t.Fatalf("expected kind=local, got %q", kind)
	}
	if name != "localext" {
		t.Fatalf("expected name=localext, got %q", name)
	}

	wantAbs, err := filepath.Abs(srcDir)
	if err != nil {
		t.Fatalf("Abs: %v", err)
	}
	if repo != wantAbs {
		t.Fatalf("expected repo to be absolute path %q, got %q", wantAbs, repo)
	}
}

func TestDeriveSourceMissingExplicitPathErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if _, _, _, err := deriveSource(missing); err == nil {
		t.Fatalf("expected error for missing local path, got nil")
	}
}

// newExtensionSource returns a local source without a binary, and an isolated
// home for the extensions.
func newExtensionSource(t *testing.T) (source, extensionsDir string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "config"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))

	source = filepath.Join(t.TempDir(), "sabx-foo")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	return source, filepath.Join(home, ".sabx", "extensions")
}

func TestFailedInstallLeavesNoFolder(t *testing.T) {
	source, extensionsDir := newExtensionSource(t)
	if _, err := Install(source, false); err == nil {
		t.Fatal("install of a source without a binary succeeded")
	}
	if folders, err := os.ReadDir(extensionsDir); err != nil || len(folders) != 0 {
		t.Errorf("folders after a failed install = %v (%v), want none", folders, err)
	}

	if err := os.WriteFile(filepath.Join(source, "sabx-foo"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(source, false); err != nil {
		t.Errorf("retry after a failed install: %v", err)
	}
}

func TestInstallForceKeepsTheWorkingCopyOnFailure(t *testing.T) {
	source, extensionsDir := newExtensionSource(t)
	binary := filepath.Join(source, "sabx-foo")
	steps := []struct {
		source    string // content of the binary in the source, "" for no binary
		installed string // content of the installed binary after the install
	}{
		{source: "v1", installed: "v1"},
		{source: "", installed: "v1"},
		{source: "v2", installed: "v2"},
	}
	for _, step := range steps {
		if err := os.RemoveAll(binary); err != nil {
			t.Fatal(err)
		}
		if step.source != "" {
			if err := os.WriteFile(binary, []byte(step.source), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Install(source, true); (err != nil) != (step.source == "") {
			t.Fatalf("install --force of %q: error = %v", step.source, err)
		}

		got, err := os.ReadFile(filepath.Join(extensionsDir, "foo", "sabx-foo"))
		if string(got) != step.installed {
			t.Errorf("binary after install --force of %q = %q (%v), want %q", step.source, got, err, step.installed)
		}
		if ext, err := Resolve("foo"); err != nil || ext.Binary != filepath.Join(extensionsDir, "foo", "sabx-foo") {
			t.Errorf("extension after install --force of %q = %+v (%v)", step.source, ext, err)
		}
		if folders, err := os.ReadDir(extensionsDir); err != nil || len(folders) != 1 {
			t.Errorf("folders after install --force of %q = %v (%v), want one", step.source, folders, err)
		}
	}
}

func TestInterruptedInstallLeavesNoFolder(t *testing.T) {
	if os.Getenv("SABX_TEST_INTERRUPT") != "" {
		_, err := Install("owner/sabx-foo", false)
		t.Skipf("install returned: %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script as git")
	}

	// Ctrl-C reaches sabx and git, because both are in the foreground group.
	_, extensionsDir := newExtensionSource(t)
	bin := t.TempDir()
	git := "#!/bin/sh\nfor target; do :; done\nmkdir \"$target\"\nkill -INT $PPID\nexit 130\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(git), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SABX_TEST_INTERRUPT", "1")
	// The signal can kill this process before Install returns.
	out, _ := exec.Command(os.Args[0], "-test.run=^TestInterruptedInstallLeavesNoFolder$", "-test.v").CombinedOutput()

	if folders, err := os.ReadDir(extensionsDir); err != nil || len(folders) != 0 {
		t.Errorf("folders after an interrupted install = %v (%v), want none\n%s", folders, err, out)
	}
}

func TestInterruptedLocalInstallStopsTheCopy(t *testing.T) {
	if source := os.Getenv("SABX_TEST_INTERRUPT"); source != "" {
		go interruptCopy(source)
		_, err := Install(source, false)
		t.Skipf("install returned: %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Skip("needs named pipes")
	}

	source, extensionsDir := newExtensionSource(t)
	if err := os.WriteFile(filepath.Join(source, "sabx-foo"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("mkfifo", filepath.Join(source, "a"), filepath.Join(source, "z")).CombinedOutput(); err != nil {
		t.Fatalf("mkfifo: %v\n%s", err, out)
	}
	t.Setenv("SABX_TEST_INTERRUPT", source)
	// The signal can kill this process before Install returns.
	out, _ := exec.Command(os.Args[0], "-test.run=^TestInterruptedLocalInstallStopsTheCopy$", "-test.v").CombinedOutput()

	if folders, err := os.ReadDir(extensionsDir); err != nil || len(folders) != 0 {
		t.Errorf("folders after an interrupted install = %v (%v), want none\n%s", folders, err, out)
	}
	if !strings.Contains(string(out), "install returned: interrupted") {
		t.Errorf("install did not report the interrupt\n%s", out)
	}
	if strings.Contains(string(out), copyWentOn) {
		t.Errorf("the copy did not stop after the interrupt\n%s", out)
	}
}

const copyWentOn = "copied the last file after the interrupt"

// interruptCopy sends Ctrl-C to this process while Install copies the pipe "a",
// and reports if Install still copies the pipe "z" after that. Opening a pipe
// for writing waits until Install opens it for reading.
func interruptCopy(source string) {
	first, err := os.OpenFile(filepath.Join(source, "a"), os.O_WRONLY, 0)
	if err != nil {
		panic(err)
	}
	// The goroutine that waits for the signal ends when it has handled it.
	goroutines := runtime.NumGoroutine()
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		panic(err)
	}
	if err := self.Signal(os.Interrupt); err != nil {
		panic(err)
	}
	for runtime.NumGoroutine() >= goroutines {
		runtime.Gosched()
	}
	_ = first.Close()

	last, err := os.OpenFile(filepath.Join(source, "z"), os.O_WRONLY, 0)
	if err != nil {
		return // the test is over and removed the pipe
	}
	fmt.Println(copyWentOn)
	_ = last.Close()
}
