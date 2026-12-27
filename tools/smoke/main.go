package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/avivsinai/sabx/internal/sabapi"
)

type smokeCommand struct {
	Name        string
	Args        []string
	Description string
	ExpectJSON  bool
	Refused     bool // SABnzbd must refuse it: exit 1, with JSON output
	Fixture     string
}

type commandReport struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Args        []string       `json:"args"`
	ExitCode    int            `json:"exit_code"`
	DurationMS  int64          `json:"duration_ms"`
	Stdout      string         `json:"stdout"`
	Stderr      string         `json:"stderr,omitempty"`
	ParsedJSON  map[string]any `json:"parsed_json,omitempty"`
	Err         string         `json:"error,omitempty"`
}

type runReport struct {
	RanAt      time.Time       `json:"ran_at"`
	BaseURL    string          `json:"base_url"`
	Commands   []commandReport `json:"commands"`
	Failures   int             `json:"failures"`
	OutputDir  string          `json:"output_dir,omitempty"`
	BinaryPath string          `json:"binary_path"`
}

func main() {
	var (
		baseURL   = flag.String("base-url", "", "SABnzbd base URL (falls back to SABX_BASE_URL)")
		apiKey    = flag.String("api-key", "", "SABnzbd API key (falls back to SABX_API_KEY)")
		binary    = flag.String("binary", "", "Path to sabx binary (defaults to temporary build)")
		outputDir = flag.String("output", "testdata/smoke/latest", "Directory for recorded fixtures")
		failFast  = flag.Bool("fail-fast", true, "Stop after the first failing command")
		record    = flag.Bool("record", true, "Persist stdout to fixture files")
		timeout   = flag.Duration("timeout", 30*time.Second, "Per-command timeout")
	)
	flag.Parse()

	if *baseURL == "" {
		*baseURL = strings.TrimSpace(os.Getenv("SABX_BASE_URL"))
	}
	if *apiKey == "" {
		*apiKey = strings.TrimSpace(os.Getenv("SABX_API_KEY"))
	}

	if *baseURL == "" || *apiKey == "" {
		fmt.Fprintln(os.Stderr, "error: base URL and API key are required (flags or SABX_BASE_URL/SABX_API_KEY)")
		os.Exit(2)
	}

	binPath, cleanup, err := resolveBinary(*binary)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if cleanup != nil {
		defer cleanup()
	}

	commands := []smokeCommand{
		{
			Name:        "notifications-email",
			Args:        []string{"notifications", "test", "email"},
			Description: "Exercise test_email notification endpoint without its settings",
			ExpectJSON:  true,
			Refused:     true,
			Fixture:     "notifications-email.json",
		},
		{
			Name:        "notifications-pushover",
			Args:        []string{"notifications", "test", "pushover"},
			Description: "Exercise test_pushover notification endpoint without its settings",
			ExpectJSON:  true,
			Refused:     true,
			Fixture:     "notifications-pushover.json",
		},
		{
			Name:        "browse-root",
			Args:        []string{"browse"},
			Description: "Browse SAB host root directory",
			ExpectJSON:  true,
			Fixture:     "browse-root.json",
		},
		{
			Name:        "browse-compact",
			Args:        []string{"browse", "--compact"},
			Description: "Browse SAB host root in compact mode",
			ExpectJSON:  true,
			Fixture:     "browse-compact.json",
		},
		{
			Name:        "debug-eval-sort",
			Args:        []string{"debug", "eval-sort", "%sn - S%0sE%0e", "--job", "Example.Show.S01E02"},
			Description: "Ensure eval_sort endpoint responds",
			ExpectJSON:  true,
			Fixture:     "debug-eval-sort.json",
		},
		{
			Name:        "watched-scan",
			Args:        []string{"watched", "scan"},
			Description: "Trigger watched_now scan",
			ExpectJSON:  true,
			Fixture:     "watched-scan.json",
		},
		{
			Name:        "orphans-list",
			Args:        []string{"status", "orphans", "list"},
			Description: "List orphaned jobs (fullstatus folders)",
			ExpectJSON:  true,
			Fixture:     "orphans-list.json",
		},
		{
			Name:        "orphans-delete-all",
			Args:        []string{"status", "orphans", "delete-all"},
			Description: "Delete all orphaned jobs",
			ExpectJSON:  true,
			Fixture:     "orphans-delete-all.json",
		},
		{
			Name:        "orphans-add-all",
			Args:        []string{"status", "orphans", "add-all"},
			Description: "Re-add all orphans to queue",
			ExpectJSON:  true,
			Fixture:     "orphans-add-all.json",
		},
	}

	report := runReport{
		RanAt:      time.Now().UTC(),
		BaseURL:    *baseURL,
		BinaryPath: binPath,
	}

	if *record {
		if err := os.MkdirAll(*outputDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "error: unable to create output directory: %v\n", err)
			os.Exit(1)
		}
		report.OutputDir = *outputDir
	}

	for _, cmd := range commands {
		res := runSmokeCommand(binPath, *baseURL, *apiKey, *timeout, cmd)
		report.Commands = append(report.Commands, res)
		failed := res.ExitCode != 0
		if cmd.Refused {
			failed = res.ExitCode != 1 || res.ParsedJSON == nil
		}
		if failed {
			report.Failures++
			if *failFast {
				break
			}
		}

		if *record {
			if err := writeFixture(*outputDir, cmd, res); err != nil {
				fmt.Fprintf(os.Stderr, "warning: failed to write fixture for %s: %v\n", cmd.Name, err)
			}
		}
	}

	readback := func(name string) func(args ...string) commandReport {
		return func(args ...string) commandReport {
			return runSmokeCommand(binPath, *baseURL, *apiKey, *timeout, smokeCommand{Name: name, Args: args})
		}
	}
	if report.Failures == 0 {
		res := smokeQueue(readback("queue-readback"))
		report.Commands = append(report.Commands, res)
		if res.ExitCode != 0 {
			report.Failures++
		}
	}
	if report.Failures == 0 {
		res := smokeNamedConfig(readback("named-config-readback"), *baseURL, *apiKey)
		report.Commands = append(report.Commands, res)
		if res.ExitCode != 0 {
			report.Failures++
		}
	}

	if err := emitReport(*record, *outputDir, report); err != nil {
		fmt.Fprintf(os.Stderr, "warning: failed to write report: %v\n", err)
	}

	for _, cmd := range report.Commands {
		fmt.Printf("[%s] exit=%d duration=%dms\n", cmd.Name, cmd.ExitCode, cmd.DurationMS)
		if cmd.Err != "" {
			fmt.Printf("  error: %s\n", cmd.Err)
		}
		if strings.TrimSpace(cmd.Stderr) != "" {
			fmt.Printf("  stderr: %s\n", strings.TrimSpace(cmd.Stderr))
		}
	}

	if report.Failures > 0 {
		fmt.Fprintf(os.Stderr, "%d smoke command(s) failed\n", report.Failures)
		if cleanup != nil {
			cleanup() // os.Exit skips the deferred call
		}
		os.Exit(1)
	}
}

const smokeNZB = `<?xml version="1.0" encoding="UTF-8"?>
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
  <file poster="sabx" date="1700000000" subject="&quot;%[1]s.bin&quot; yEnc (1/1)">
    <groups><group>alt.binaries.test</group></groups>
    <segments><segment bytes="1000" number="1">%[1]s@sabx.invalid</segment></segments>
  </file>
</nzb>
`

// smokeQueue adds two jobs, changes them, and reads the queue back after each
// change, because an exit code does not prove that SABnzbd applied it. It
// returns the last command, marked as failed if a check failed.
func smokeQueue(run func(args ...string) commandReport) (res commandReport) {
	dir, err := os.MkdirTemp("", "sabx-smoke-nzb-*")
	if err != nil {
		return commandReport{Name: "queue-readback", ExitCode: -1, Err: err.Error()}
	}
	defer func() { _ = os.RemoveAll(dir) }()

	const jobA, jobB = "sabx-smoke-a", "sabx-smoke-b"
	ids := map[string]string{}
	purge := []string{"queue", "purge", "--search", "sabx-smoke-", "--with-data"}
	defer func() {
		if res.ExitCode != 0 {
			run(purge...)
			run("status", "orphans", "delete", jobA)
			run("queue", "resume")
		}
	}()
	steps := []struct {
		args    []string
		want    string // the smoke jobs in queue order, with their priority
		refused bool
		orphans string // the smoke job folders left after a purge
	}{
		{args: []string{"queue", "pause"}},
		{args: []string{"queue", "add", "file", jobA}, want: "sabx-smoke-a=Normal"},
		{args: []string{"queue", "add", "file", jobB}, want: "sabx-smoke-a=Normal sabx-smoke-b=Normal"},
		{args: []string{"queue", "item", "priority", jobB, "1"}, want: "sabx-smoke-b=High sabx-smoke-a=Normal"},
		{args: []string{"queue", "item", "move", jobB, "bottom"}, want: "sabx-smoke-a=Normal sabx-smoke-b=Normal"},
		{args: []string{"queue", "item", "move", jobB, "top"}, want: "sabx-smoke-b=Normal sabx-smoke-a=Normal"},
		{args: []string{"queue", "item", "delete", "SABnzbd_nzo_unknown"}, want: "sabx-smoke-b=Normal sabx-smoke-a=Normal", refused: true},
		{args: []string{"queue", "purge", "--search", jobA}, want: "sabx-smoke-b=Normal", orphans: jobA},
		{args: purge, orphans: jobA},
		{args: purge, orphans: jobA}, // nothing left to purge is not a failure
		{args: []string{"status", "orphans", "delete", jobA}},
		{args: []string{"queue", "resume"}},
	}

	for _, step := range steps {
		args := slices.Clone(step.args)
		for i, arg := range args {
			// Only these two take a file or an ID; the others take the job name.
			if (args[1] != "add" && args[1] != "item") || (arg != jobA && arg != jobB) {
				continue
			}
			if id, ok := ids[arg]; ok {
				args[i] = id
				continue
			}
			args[i] = filepath.Join(dir, arg+".nzb")
			if err := os.WriteFile(args[i], fmt.Appendf(nil, smokeNZB, arg), 0o644); err != nil {
				return commandReport{Name: "queue-readback", ExitCode: -1, Err: err.Error()}
			}
		}

		res = run(args...)
		if step.refused != (res.ExitCode != 0) {
			res.Err = fmt.Sprintf("%s: exit %d, want a refusal: %v", strings.Join(args, " "), res.ExitCode, step.refused)
			res.ExitCode = -1
			return res
		}

		list := run("queue", "list")
		var queue struct {
			Slots []struct {
				ID       string `json:"nzo_id"`
				Name     string `json:"filename"`
				Priority string `json:"priority"`
				TimeLeft string `json:"timeleft"`
			} `json:"slots"`
		}
		if err := json.Unmarshal([]byte(list.Stdout), &queue); err != nil {
			list.Err = strings.TrimSpace(list.Err + "\njson decode error: " + err.Error())
			list.ExitCode = -1
			return list
		}
		var got []string
		for _, slot := range queue.Slots {
			if slot.Name == jobA || slot.Name == jobB {
				ids[slot.Name] = slot.ID
				got = append(got, slot.Name+"="+slot.Priority)
				if slot.TimeLeft == "" {
					list.Err = "no timeleft for " + slot.Name
					list.ExitCode = -1
					return list
				}
			}
		}
		if strings.Join(got, " ") != step.want {
			res.Err = fmt.Sprintf("%s: queue is %q, want %q", strings.Join(args, " "), strings.Join(got, " "), step.want)
			res.ExitCode = -1
			return res
		}

		if args[1] != "purge" {
			continue
		}
		list = run("status", "orphans", "list")
		var folders struct {
			Orphans []string `json:"orphans"`
		}
		if err := json.Unmarshal([]byte(list.Stdout), &folders); err != nil {
			list.Err = strings.TrimSpace(list.Err + "\njson decode error: " + err.Error())
			list.ExitCode = -1
			return list
		}
		left := slices.DeleteFunc(folders.Orphans, func(name string) bool { return !strings.HasPrefix(name, "sabx-smoke-") })
		if strings.Join(left, " ") != step.orphans {
			res.Err = fmt.Sprintf("%s: orphaned folders are %q, want %q", strings.Join(args, " "), strings.Join(left, " "), step.orphans)
			res.ExitCode = -1
			return res
		}
	}
	return res
}

// smokeNamedConfig changes one server, category and feed, and reads the section
// back with its list command after each change. It returns the last command,
// marked as failed if a check failed.
func smokeNamedConfig(run func(args ...string) commandReport, baseURL, apiKey string) (res commandReport) {
	fail := func(err error) commandReport {
		return commandReport{Name: "named-config-readback", ExitCode: -1, Err: err.Error()}
	}

	// sabx has no command to add a server. The server is disabled, so SABnzbd
	// does not connect to it.
	client, err := sabapi.NewClient(baseURL, apiKey)
	if err != nil {
		return fail(err)
	}
	server := url.Values{"displayname": {"Sabx Smoke"}, "host": {"old.invalid"}, "enable": {"0"}, "quota": {"10G"}}
	if _, err := client.ConfigSet(context.Background(), "servers", "sabx-smoke", server); err != nil {
		return fail(err)
	}
	defer func() {
		if res.ExitCode != 0 {
			run("config", "delete", "servers", "--name", "sabx-smoke")
			run("categories", "delete", "sabx-smoke")
			run("rss", "delete", "sabx-smoke")
		}
	}()

	// Names that the lists had before the run.
	known := map[string]bool{}
	for _, list := range []string{"server list", "categories list", "rss list"} {
		res := run(strings.Fields(list)...)
		items, err := listedItems(res.Stdout)
		if err != nil {
			return fail(fmt.Errorf("%s: %w", list, err))
		}
		for _, item := range items {
			if item["name"] != "sabx-smoke" {
				known[fmt.Sprint(list, item["name"])] = true
			}
		}
	}

	const configSet = "config set servers --name sabx-smoke --set "
	steps := []struct {
		args    string
		list    string
		field   string
		want    string // the new items in the list, with their field
		refused bool
	}{
		{args: configSet + "host=new.invalid", list: "server list", field: "host", want: "sabx-smoke=new.invalid"},
		// SABnzbd resets usage_at_start if the second command omits the quota.
		{args: configSet + "usage_at_start=5", list: "server list", field: "usage_at_start", want: "sabx-smoke=5"},
		{args: configSet + "host=old.invalid", list: "server list", field: "usage_at_start", want: "sabx-smoke=5"},
		{args: "config set servers --name sabx-typo --set host=new.invalid", list: "server list", field: "host", want: "sabx-smoke=old.invalid", refused: true},
		{args: "schedule list", list: "server list", field: "host", want: "sabx-smoke=old.invalid", refused: true},
		{args: "config delete servers --name sabx-smoke", list: "server list", field: "host"},

		{args: "categories add sabx-smoke --dir sabx-smoke", list: "categories list", field: "dir", want: "sabx-smoke=sabx-smoke"},
		{args: "categories set sabx-smoke --set dir=", list: "categories list", field: "dir", want: "sabx-smoke="},
		{args: "categories delete sabx-smoke", list: "categories list", field: "dir"},

		{args: "rss add sabx-smoke --url https://sabx.invalid/rss", list: "rss list", field: "enabled", want: "sabx-smoke=true"},
		{args: "rss set sabx-smoke --set enable=0", list: "rss list", field: "enabled", want: "sabx-smoke=false"},
		{args: "rss delete sabx-smoke", list: "rss list", field: "enabled"},
	}

	for _, step := range steps {
		res = run(strings.Fields(step.args)...)
		if step.refused != (res.ExitCode != 0) {
			res.Err = fmt.Sprintf("%s: exit %d, want a refusal: %v", step.args, res.ExitCode, step.refused)
			res.ExitCode = -1
			return res
		}
		items, err := listedItems(run(strings.Fields(step.list)...).Stdout)
		if err != nil {
			return fail(fmt.Errorf("%s: %w", step.list, err))
		}
		var got []string
		for _, item := range items {
			if !known[fmt.Sprint(step.list, item["name"])] {
				got = append(got, fmt.Sprintf("%v=%v", item["name"], item[step.field]))
			}
		}
		if strings.Join(got, " ") != step.want {
			res.Err = fmt.Sprintf("%s: %s shows %q, want %q", step.args, step.list, strings.Join(got, " "), step.want)
			res.ExitCode = -1
			return res
		}
	}
	return res
}

// listedItems returns the named items in the JSON output of a list command.
func listedItems(stdout string) ([]map[string]any, error) {
	var decoded any
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
		return nil, err
	}
	var items []map[string]any
	var collect func(value any)
	collect = func(value any) {
		switch v := value.(type) {
		case []any:
			for _, item := range v {
				collect(item)
			}
		case map[string]any:
			if _, ok := v["name"]; ok {
				items = append(items, v)
				return
			}
			for _, nested := range v {
				collect(nested)
			}
		}
	}
	collect(decoded)
	return items, nil
}

func resolveBinary(userPath string) (string, func(), error) {
	if userPath != "" {
		if _, err := os.Stat(userPath); err != nil {
			return "", nil, err
		}
		return userPath, nil, nil
	}

	tmpDir, err := os.MkdirTemp("", "sabx-smoke-*")
	if err != nil {
		return "", nil, err
	}
	binPath := filepath.Join(tmpDir, "sabx-smoke")

	build := exec.Command("go", "build", "-o", binPath, "./cmd/sabx")
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	build.Env = os.Environ()
	if err := build.Run(); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", nil, fmt.Errorf("failed to build sabx: %w", err)
	}

	cleanup := func() {
		_ = os.RemoveAll(tmpDir)
	}
	return binPath, cleanup, nil
}

func runSmokeCommand(binary, baseURL, apiKey string, timeout time.Duration, cmd smokeCommand) commandReport {
	args := append([]string{"--base-url", baseURL, "--api-key", apiKey, "--json"}, cmd.Args...)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	execCmd := exec.CommandContext(ctx, binary, args...)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	execCmd.Stdout = &stdout
	execCmd.Stderr = &stderr

	start := time.Now()
	err := execCmd.Run()
	duration := time.Since(start)

	report := commandReport{
		Name:        cmd.Name,
		Description: cmd.Description,
		Args:        cmd.Args,
		DurationMS:  duration.Milliseconds(),
		Stdout:      stdout.String(),
		Stderr:      stderr.String(),
	}

	if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		report.Err = "command timed out"
		report.ExitCode = -1
		return report
	}

	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			report.ExitCode = exitErr.ExitCode()
		} else {
			report.ExitCode = -1
		}
		report.Err = err.Error()
	} else {
		report.ExitCode = 0
	}

	if cmd.ExpectJSON {
		var decoded map[string]any
		if parseErr := json.Unmarshal(stdout.Bytes(), &decoded); parseErr != nil {
			report.Err = strings.TrimSpace(report.Err + "\njson decode error: " + parseErr.Error())
			if report.ExitCode == 0 {
				report.ExitCode = -1
			}
		} else {
			report.ParsedJSON = decoded
		}
	}

	return report
}

func writeFixture(dir string, cmd smokeCommand, report commandReport) error {
	if report.ParsedJSON == nil {
		return os.WriteFile(filepath.Join(dir, cmd.Fixture), []byte(report.Stdout), 0o644)
	}

	normalized := redactDynamicFields(report.ParsedJSON)
	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, cmd.Fixture), append(data, '\n'), 0o644)
}

func emitReport(record bool, dir string, report runReport) error {
	if !record {
		return nil
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "report.json"), append(data, '\n'), 0o644)
}

func redactDynamicFields(payload map[string]any) map[string]any {
	clean := make(map[string]any, len(payload))
	for k, v := range payload {
		switch val := v.(type) {
		case string:
			if strings.HasPrefix(strings.ToLower(k), "apikey") || strings.Contains(strings.ToLower(k), "apikey") {
				clean[k] = "***redacted***"
				continue
			}
			clean[k] = val
		case map[string]any:
			clean[k] = redactDynamicFields(val)
		case []any:
			clean[k] = redactSlice(val)
		default:
			clean[k] = val
		}
	}
	return clean
}

func redactSlice(in []any) []any {
	out := make([]any, len(in))
	for i, v := range in {
		switch val := v.(type) {
		case map[string]any:
			out[i] = redactDynamicFields(val)
		case []any:
			out[i] = redactSlice(val)
		default:
			out[i] = val
		}
	}
	return out
}
