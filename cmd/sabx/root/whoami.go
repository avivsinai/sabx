package root

import (
	"fmt"

	"github.com/spf13/cobra"
)

func whoamiCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "whoami",
		Short: jsonShort("Show the connected SABnzbd instance"),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			if app.Client == nil {
				return fmt.Errorf("no active session; run 'sabx login'")
			}

			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			queue, err := app.Client.Queue(ctx, 0, 1, "")
			if err != nil {
				return err
			}

			if app.Printer.JSON {
				payload := map[string]any{
					"profile":     app.ProfileName,
					"base_url":    app.BaseURL,
					"version":     queue.Version,
					"paused":      queue.Paused,
					"speed_kbps":  queue.Speed,
					"speed_limit": queue.SpeedLimit,
				}
				return app.Printer.Print(payload)
			}

			return app.Printer.Print(fmt.Sprintf("%s (%s) %s", app.BaseURL, queue.Version, queue.Summary()))
		},
	}

	return cmd
}
