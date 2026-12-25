package extensions

import (
	"os"
	"path/filepath"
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

func TestFailedInstallLeavesTheExtensionsAsTheyWere(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "config"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("PATH", "")

	source := filepath.Join(t.TempDir(), "sabx-foo")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(source, "sabx-foo")
	writeBinary := func(content string) {
		t.Helper()
		if err := os.WriteFile(binary, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step, wantContent string) {
		t.Helper()
		folders, err := os.ReadDir(filepath.Join(home, ".sabx", "extensions"))
		if err != nil {
			t.Fatal(err)
		}
		ext, err := Resolve("foo")
		if wantContent == "" {
			if len(folders) != 0 || err == nil {
				t.Errorf("%s: folders = %v, extension = %+v, want none", step, folders, ext)
			}
			return
		}
		if err != nil {
			t.Errorf("%s: %v", step, err)
			return
		}
		content, err := os.ReadFile(ext.Binary)
		if err != nil || string(content) != wantContent || len(folders) != 1 {
			t.Errorf("%s: binary = %q (%v), folders = %v, want %q in one folder", step, content, err, folders, wantContent)
		}
	}

	if _, err := Install(source, false); err == nil {
		t.Fatal("install of a source without a binary succeeded")
	}
	check("failed install", "")

	writeBinary("v1")
	if _, err := Install(source, false); err != nil {
		t.Errorf("retry after a failed install: %v", err)
	}
	check("retry", "v1")

	if err := os.Remove(binary); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(source, true); err == nil {
		t.Fatal("install --force of a source without a binary succeeded")
	}
	check("failed install --force", "v1")

	writeBinary("v2")
	if _, err := Install(source, true); err != nil {
		t.Errorf("install --force: %v", err)
	}
	check("install --force", "v2")
}
