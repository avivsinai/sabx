package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
)

type InstalledExtension struct {
	Name       string `json:"name"`
	Binary     string `json:"binary"`
	Source     string `json:"source"`
	Kind       string `json:"kind"`
	InstallDir string `json:"install_dir,omitempty"`
}

var (
	errBinaryNotFound = errors.New("extension binary not found")
)

// List returns installed extensions (metadata + PATH discovery).
func List() ([]InstalledExtension, error) {
	meta, err := loadMetadata()
	if err != nil {
		return nil, err
	}

	result := make([]InstalledExtension, 0, len(meta.Extensions)+4)
	seen := map[string]struct{}{}

	for name, ext := range meta.Extensions {
		if ext.Kind == "git" || ext.Kind == "local" {
			if _, err := os.Stat(ext.Binary); errors.Is(err, fs.ErrNotExist) {
				// skip missing binary but keep metadata for debugging
				continue
			}
		}
		ext.Name = name
		result = append(result, ext)
		seen[name] = struct{}{}
	}

	pathExts := discoverPATH()
	for name, bin := range pathExts {
		if _, exists := seen[name]; exists {
			continue
		}
		result = append(result, InstalledExtension{
			Name:   name,
			Binary: bin,
			Kind:   "path",
			Source: "PATH",
		})
	}

	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

// Install clones or links an extension into the sabx extension dir.
func Install(source string, overwrite bool) (InstalledExtension, error) {
	name, repoURL, installKind, err := deriveSource(source)
	if err != nil {
		return InstalledExtension{}, err
	}

	dirs, err := ensureDirs()
	if err != nil {
		return InstalledExtension{}, err
	}

	targetDir := filepath.Join(dirs.extensionsDir, name)
	if _, err := os.Stat(targetDir); err == nil {
		if !overwrite {
			return InstalledExtension{}, fmt.Errorf("extension %q already installed", name)
		}
	}

	// Ctrl-C also stops git; stay alive to remove the unfinished copy. A second
	// Ctrl-C kills sabx.
	interrupted, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	context.AfterFunc(interrupted, stop)

	// Prepare the new copy beside the installed one, so that a failure leaves
	// the installed one as it is.
	stagingDir, err := os.MkdirTemp(dirs.extensionsDir, ".install-*")
	if err != nil {
		return InstalledExtension{}, err
	}
	defer func() { _ = os.RemoveAll(stagingDir) }()
	newDir := filepath.Join(stagingDir, "new")
	oldDir := filepath.Join(stagingDir, "old")

	switch installKind {
	case "git":
		err = cloneRepo(repoURL, newDir)
	case "local":
		err = copyLocalDirectory(interrupted, repoURL, newDir)
	default:
		err = fmt.Errorf("unsupported source kind %q", installKind)
	}
	if interrupted.Err() != nil {
		return InstalledExtension{}, errors.New("interrupted")
	}
	if err != nil {
		return InstalledExtension{}, err
	}

	binaryPath, err := findBinary(newDir, name)
	if err != nil {
		return InstalledExtension{}, err
	}

	if err := os.Chmod(binaryPath, 0o755); err != nil && !errors.Is(err, fs.ErrPermission) {
		return InstalledExtension{}, err
	}

	relBinary, err := filepath.Rel(newDir, binaryPath)
	if err != nil {
		return InstalledExtension{}, err
	}

	meta, err := loadMetadata()
	if err != nil {
		return InstalledExtension{}, err
	}

	meta.Extensions[name] = InstalledExtension{
		Name:       name,
		Binary:     filepath.Join(targetDir, relBinary),
		Source:     source,
		Kind:       installKind,
		InstallDir: targetDir,
	}

	if err := os.Rename(targetDir, oldDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return InstalledExtension{}, err
	}
	err = os.Rename(newDir, targetDir)
	if err == nil {
		err = saveMetadata(meta)
	}
	if err != nil {
		_ = os.RemoveAll(targetDir)
		_ = os.Rename(oldDir, targetDir)
		return InstalledExtension{}, err
	}

	return meta.Extensions[name], nil
}

// Remove deletes an installed extension and its metadata entry.
func Remove(name string) error {
	meta, err := loadMetadata()
	if err != nil {
		return err
	}
	ext, ok := meta.Extensions[name]
	if !ok {
		return fmt.Errorf("extension %q not installed", name)
	}

	if ext.InstallDir != "" {
		_ = os.RemoveAll(ext.InstallDir)
	}

	delete(meta.Extensions, name)
	return saveMetadata(meta)
}

// Exec delegates to an installed extension binary with passthrough stdio.
func Exec(name string, args []string) error {
	ext, err := Resolve(name)
	if err != nil {
		return err
	}
	cmd := exec.Command(ext.Binary, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	return cmd.Run()
}

// Resolve locates an extension by name (installed metadata or PATH).
func Resolve(name string) (InstalledExtension, error) {
	meta, err := loadMetadata()
	if err != nil {
		return InstalledExtension{}, err
	}

	if ext, ok := meta.Extensions[name]; ok {
		if _, err := os.Stat(ext.Binary); err == nil {
			return ext, nil
		}
	}

	if pathExts := discoverPATH(); pathExts[name] != "" {
		return InstalledExtension{
			Name:   name,
			Binary: pathExts[name],
			Kind:   "path",
			Source: "PATH",
		}, nil
	}

	return InstalledExtension{}, fmt.Errorf("extension %q not found", name)
}

// ExtractExtensionCommand identifies the extension command from CLI args.
func ExtractExtensionCommand(args []string) (name string, extArgs []string, ok bool) {
	// Skip global flags (long form only).
	skipNext := false
	for i := 0; i < len(args); i++ {
		if skipNext {
			skipNext = false
			continue
		}
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				return args[i+1], args[i+2:], true
			}
			return "", nil, false
		}
		if strings.HasPrefix(arg, "--") {
			if arg == "--profile" || arg == "--base-url" || arg == "--api-key" {
				skipNext = true
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg, args[i+1:], true
	}
	return "", nil, false
}

// helper structures & functions

type metadata struct {
	Extensions map[string]InstalledExtension `json:"extensions"`
}

type dirs struct {
	configDir     string
	extensionsDir string
}

func ensureDirs() (dirs, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return dirs{}, err
	}
	configDir = filepath.Join(configDir, "sabx")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return dirs{}, err
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return dirs{}, err
	}
	extDir := filepath.Join(home, ".sabx", "extensions")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		return dirs{}, err
	}

	return dirs{configDir: configDir, extensionsDir: extDir}, nil
}

func metadataPath() (string, error) {
	dirs, err := ensureDirs()
	if err != nil {
		return "", err
	}
	return filepath.Join(dirs.configDir, "extensions.json"), nil
}

func loadMetadata() (metadata, error) {
	path, err := metadataPath()
	if err != nil {
		return metadata{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return metadata{Extensions: map[string]InstalledExtension{}}, nil
		}
		return metadata{}, err
	}
	var meta metadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return metadata{}, err
	}
	if meta.Extensions == nil {
		meta.Extensions = map[string]InstalledExtension{}
	}
	return meta, nil
}

func saveMetadata(meta metadata) error {
	path, err := metadataPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func deriveSource(source string) (name, repo string, kind string, err error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", "", "", errors.New("source is required")
	}

	resolvedPath, ok, err := resolveExistingPath(source)
	if err != nil {
		return "", "", "", err
	}
	if ok {
		base := filepath.Base(resolvedPath)
		name = strings.TrimPrefix(base, "sabx-")
		if name == "" {
			name = base
		}
		return name, resolvedPath, "local", nil
	}
	if looksLikePath(source) {
		return "", "", "", fmt.Errorf("local source path %q not found", source)
	}

	repo = source
	if strings.HasPrefix(repo, "http://") || strings.HasPrefix(repo, "https://") {
		// Leave the URL as-is; git can clone without a .git suffix.
		return extensionNameFromRepo(repo), repo, "git", nil
	}
	if strings.HasPrefix(repo, "git@") || strings.HasPrefix(repo, "ssh://") {
		return extensionNameFromRepo(repo), repo, "git", nil
	}

	// Treat everything else as a GitHub shorthand (owner/repo) or git URL fragment.
	repo = fmt.Sprintf("https://github.com/%s", repo)
	if !strings.HasSuffix(repo, ".git") {
		repo += ".git"
	}
	return extensionNameFromRepo(repo), repo, "git", nil
}

func looksLikePath(source string) bool {
	if source == "." || source == ".." {
		return true
	}
	if strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") || strings.HasPrefix(source, "~") {
		return true
	}
	if filepath.IsAbs(source) || filepath.VolumeName(source) != "" {
		return true
	}
	if strings.Contains(source, "\\") {
		// Likely a Windows path on a non-Windows host.
		return true
	}
	return false
}

func resolveExistingPath(source string) (string, bool, error) {
	candidates := []string{source}
	if strings.HasPrefix(source, "~") {
		expanded, err := expandHome(source)
		if err != nil {
			return "", false, err
		}
		candidates = append(candidates, expanded)
	}
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		if _, err := os.Stat(candidate); err == nil {
			abs, err := filepath.Abs(candidate)
			if err != nil {
				return "", false, err
			}
			return abs, true, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", false, err
		}
	}
	return "", false, nil
}

func expandHome(path string) (string, error) {
	if path == "~" {
		return os.UserHomeDir()
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

func extensionNameFromRepo(repo string) string {
	base := filepath.Base(strings.TrimSuffix(repo, ".git"))
	name := strings.TrimPrefix(base, "sabx-")
	if name == "" {
		name = base
	}
	return name
}

func cloneRepo(url, target string) error {
	cmd := exec.Command("git", "clone", "--depth", "1", url, target)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func copyLocalDirectory(ctx context.Context, src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Name() == ".git" {
			continue
		}
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyLocalDirectory(ctx, srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		srcFile, err := os.Open(srcPath)
		if err != nil {
			return err
		}

		dstFile, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			_ = srcFile.Close()
			return err
		}
		if _, err := io.Copy(dstFile, srcFile); err != nil {
			_ = srcFile.Close()
			_ = dstFile.Close()
			return err
		}
		if err := srcFile.Close(); err != nil {
			_ = dstFile.Close()
			return err
		}
		if err := dstFile.Close(); err != nil {
			return err
		}
	}
	return nil
}

func findBinary(dir, name string) (string, error) {
	expected := fmt.Sprintf("sabx-%s", name)
	var found string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Base(path) == expected {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("%w: expected %s", errBinaryNotFound, expected)
	}
	return found, nil
}

func discoverPATH() map[string]string {
	result := map[string]string{}
	pathEnv := os.Getenv("PATH")
	for _, dir := range filepath.SplitList(pathEnv) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasPrefix(name, "sabx-") {
				continue
			}
			extName := strings.TrimPrefix(name, "sabx-")
			full := filepath.Join(dir, name)
			result[extName] = full
		}
	}
	return result
}
