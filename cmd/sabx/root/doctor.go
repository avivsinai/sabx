package root

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

func doctorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: jsonShort("Diagnose connectivity issues"),
		Long:  appendJSONLong("Checks that SABnzbd answers and that the queue is readable. Exits non-zero if a check fails."),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			if app.Client == nil {
				return fmt.Errorf("not logged in; run 'sabx login'")
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			checks := map[string]string{}

			version, versionErr := app.Client.Version(ctx)
			if versionErr == nil {
				checks["version"] = version.Version
			} else {
				checks["version_error"] = versionErr.Error()
				versionErr = fmt.Errorf("version check failed: %w", versionErr)
			}

			queue, queueErr := app.Client.Queue(ctx, 0, 1, "")
			if queueErr == nil {
				checks["status"] = queue.Summary()
				checks["queue_accessible"] = fmt.Sprintf("slots=%d", len(queue.Slots))
			} else {
				checks["status_error"] = queueErr.Error()
				checks["queue_error"] = queueErr.Error()
				queueErr = fmt.Errorf("queue check failed: %w", queueErr)
			}

			if err := app.Printer.Print(checks); err != nil {
				return err
			}
			return errors.Join(versionErr, queueErr)
		},
	}
	return cmd
}
