package root

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/avivsinai/sabx/internal/sabapi"
)

const defaultTailLines = 50

func logsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logs",
		Short: jsonShort("Inspect SABnzbd application logs"),
		Long:  appendJSONLong("Display recent SABnzbd log lines for troubleshooting."),
	}
	cmd.AddCommand(logsListCmd())
	cmd.AddCommand(logsTailCmd())
	return cmd
}

func logsListCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"show"},
		Short:   jsonShort("List log lines (optionally limited)"),
		Long:    appendJSONLong("Fetches SABnzbd's sanitized log output, without the copy of sabnzbd.ini that SABnzbd appends to it. Combine with --lines to constrain results."),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}

			lines, err := fetchLogLines(cmd.Context(), app.Client)
			if err != nil {
				return err
			}
			lines = lastLines(lines, limit)

			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{
					"lines": lines,
					"count": len(lines),
				})
			}
			return app.Printer.Print(strings.Join(lines, "\n"))
		},
	}
	cmd.Flags().IntVar(&limit, "lines", 0, "Only show the last N lines")
	return cmd
}

func logsTailCmd() *cobra.Command {
	var limit int
	var follow bool
	var interval time.Duration
	cmd := &cobra.Command{
		Use:   "tail",
		Short: jsonShort("Tail the end of the log"),
		Long:  appendJSONLong("Shows the most recent SABnzbd log lines. With --follow, each poll downloads the whole log (up to about 5 MB with the default SABnzbd log size), because the SABnzbd API cannot send only the new lines; use --interval to change how often. --follow does not work with --json."),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			if limit <= 0 {
				limit = defaultTailLines
			}
			if follow && app.Printer.JSON {
				return errors.New("follow mode is not compatible with --json")
			}

			ctx := cmd.Context()

			lines, err := fetchLogLines(ctx, app.Client)
			if err != nil {
				return err
			}
			tail := lastLines(lines, limit)

			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{
					"lines": tail,
					"count": len(tail),
				})
			}

			if err := app.Printer.Print(strings.Join(tail, "\n")); err != nil {
				return err
			}

			if !follow {
				return nil
			}

			printed := len(lines)
			ticker := time.NewTicker(interval)
			defer ticker.Stop()

			for {
				select {
				case <-ctx.Done():
					return nil
				case <-ticker.C:
					lines, err := fetchLogLines(ctx, app.Client)
					if err != nil {
						return err
					}

					var fresh []string
					if len(lines) < printed {
						// Log rotated or truncated; print fresh tail.
						fresh = lastLines(lines, limit)
					} else {
						fresh = lines[printed:]
					}
					printed = len(lines)
					if len(fresh) > 0 {
						if err := app.Printer.Print(strings.Join(fresh, "\n")); err != nil {
							return err
						}
					}
				}
			}
		},
	}
	cmd.Flags().IntVar(&limit, "lines", defaultTailLines, "Number of lines to display")
	cmd.Flags().BoolVar(&follow, "follow", false, "Poll for new log lines")
	cmd.Flags().DurationVar(&interval, "interval", 10*time.Second, "Time between polls in follow mode; each poll downloads the whole log")
	return cmd
}

// fetchLogLines returns the log without the copy of sabnzbd.ini that SABnzbd
// appends to it. The copy starts at the last block of __version__ and
// __encoding__ lines.
func fetchLogLines(ctx context.Context, client *sabapi.Client) ([]string, error) {
	reqCtx, cancel := timeoutContext(ctx)
	defer cancel()

	data, err := client.ShowLog(reqCtx)
	if err != nil {
		return nil, err
	}

	lines := splitLogLines(data)
	iniStart := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "__version__") || strings.HasPrefix(lines[i], "__encoding__") {
			iniStart = i
		} else if iniStart >= 0 {
			break
		}
	}
	if iniStart < 0 {
		return nil, errors.New("cannot separate the log from the copy of sabnzbd.ini in the SABnzbd reply; nothing is shown because the copy can hold secrets")
	}
	return lines[:iniStart], nil
}

func lastLines(lines []string, limit int) []string {
	if limit > 0 && len(lines) > limit {
		return lines[len(lines)-limit:]
	}
	return lines
}

func splitLogLines(data string) []string {
	data = strings.ReplaceAll(data, "\r\n", "\n")
	lines := strings.Split(data, "\n")
	// Drop trailing empty line if the log ended with newline.
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
