package root

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/avivsinai/sabx/internal/sabapi"
)

func historyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "history",
		Short: jsonShort("Inspect past downloads"),
	}

	cmd.AddCommand(historyListCmd())
	cmd.AddCommand(historyDeleteCmd())
	cmd.AddCommand(historyRetryCmd())
	cmd.AddCommand(historyMarkCompletedCmd())

	return cmd
}

func historyListCmd() *cobra.Command {
	var limit int
	var failedOnly bool
	var completedOnly bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: jsonShort("List history entries"),
		Long:  appendJSONLong("Lists the newest history entries. Without --limit, SABnzbd returns the number in its history_limit setting, 10 by default. A note shows if there are more; with --json it goes to stderr."),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			history, err := app.Client.HistoryFiltered(ctx, sabapi.HistoryFilter{Failed: failedOnly, Completed: completedOnly}, limit)
			if err != nil {
				return err
			}

			slots := history.Slots
			if completedOnly { // SABnzbd before 4.2 does not filter
				filtered := make([]sabapi.HistorySlot, 0, len(slots))
				for _, slot := range slots {
					if strings.EqualFold(slot.Status, "Completed") {
						filtered = append(filtered, slot)
					}
				}
				slots = filtered
			}
			count := fmt.Sprintf("%d history entries", len(slots))
			if history.Total > len(slots) {
				count = fmt.Sprintf("%d of %d history entries; use --limit to see more", len(slots), history.Total)
			}
			if app.Printer.JSON {
				if history.Total > len(slots) {
					app.Printer.Error("%s", count)
				}
				return app.Printer.Print(slots)
			}

			headers := []string{"ID", "Name", "Status", "Category", "Failure"}
			rows := make([][]string, 0, len(slots))
			for _, slot := range slots {
				rows = append(rows, []string{slot.NZOID, slot.Name, slot.Status, slot.Category, slot.FailMessage})
			}
			if err := app.Printer.Table(headers, rows); err != nil {
				return err
			}
			return app.Printer.Print(count)
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 0, "Limit number of rows")
	cmd.Flags().BoolVar(&failedOnly, "failed", false, "Only show failed items")
	cmd.Flags().BoolVar(&completedOnly, "completed", false, "Only show completed items")
	cmd.MarkFlagsMutuallyExclusive("failed", "completed")
	return cmd
}

// splitHistoryIDs splits args into the ids with a history entry and an error
// that names the others.
func splitHistoryIDs(ctx context.Context, client *sabapi.Client, args []string, archive bool) ([]string, error, error) {
	ids := strings.FieldsFunc(strings.Join(args, ","), func(r rune) bool { return r == ',' || r == ' ' })
	if len(ids) == 0 {
		return nil, nil, errors.New("provide at least one nzo-id")
	}
	known, err := client.HistoryKnownIDs(ctx, ids, archive)
	if err != nil {
		return nil, nil, err
	}
	missing := slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(known, id) })
	if len(missing) == 0 {
		return known, nil, nil
	}
	return known, fmt.Errorf("not in the history: %s", strings.Join(missing, ", ")), nil
}

func historyDeleteCmd() *cobra.Command {
	var deleteAll bool
	var deleteFailed bool
	var permanent bool

	cmd := &cobra.Command{
		Use:   "delete [nzo-id ...]",
		Short: jsonShort("Delete history entries"),
		Long:  appendJSONLong("Removes entries from the visible history. SABnzbd keeps them, with the full source URL, in its archive, unless its disable_archive setting is on or the job is still in post-processing. Use --permanent to delete them for good; it also deletes entries that are already in the archive. An unknown ID exits 1; the other IDs are still deleted."),
		Args: func(cmd *cobra.Command, args []string) error {
			if deleteAll || deleteFailed {
				if len(args) > 0 {
					return errors.New("give nzo-ids or --all/--failed, not both")
				}
				return nil
			}
			if len(args) == 0 {
				return errors.New("provide at least one nzo-id or use --all/--failed")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			ids := args
			var missing error
			if !deleteAll && !deleteFailed {
				if ids, missing, err = splitHistoryIDs(ctx, app.Client, args, permanent); err != nil {
					return err
				}
				if len(ids) == 0 {
					return missing
				}
			}
			if err := app.Client.DeleteHistory(ctx, ids, deleteFailed, deleteAll, permanent); err != nil {
				return err
			}

			var target string
			if deleteAll {
				target = "all entries"
			} else if deleteFailed {
				target = "failed entries"
			} else {
				target = strings.Join(ids, ",")
			}

			var receipt any = fmt.Sprintf("Deleted %s from the visible history. SABnzbd can keep a copy in its archive; use --permanent to delete that too", target)
			if permanent {
				receipt = fmt.Sprintf("Permanently deleted %s", target)
			}
			if app.Printer.JSON {
				receipt = map[string]any{"deleted": target, "permanent": permanent}
			}
			return errors.Join(app.Printer.Print(receipt), missing)
		},
	}

	cmd.Flags().BoolVar(&deleteAll, "all", false, "Remove all completed and failed items")
	cmd.Flags().BoolVar(&deleteFailed, "failed", false, "Remove only failed items")
	cmd.Flags().BoolVar(&permanent, "permanent", false, "Delete for good, also from the archive")
	return cmd
}

func historyRetryCmd() *cobra.Command {
	var retryAll bool
	cmd := &cobra.Command{
		Use:   "retry [nzo-id]",
		Short: jsonShort("Re-queue history entries"),
		Args: func(cmd *cobra.Command, args []string) error {
			if retryAll {
				if len(args) > 0 {
					return errors.New("do not provide IDs when using --all")
				}
				return nil
			}
			if len(args) != 1 {
				return errors.New("provide an nzo-id or use --all")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()
			if retryAll {
				if err := app.Client.HistoryRetryAll(ctx); err != nil {
					return err
				}
				return app.Printer.Print("Re-queued all failed history entries")
			}
			if err := app.Client.HistoryRetry(ctx, args[0]); err != nil {
				return err
			}
			return app.Printer.Print(fmt.Sprintf("Re-queued %s", args[0]))
		},
	}
	cmd.Flags().BoolVar(&retryAll, "all", false, "Retry all failed history entries")
	return cmd
}

func historyMarkCompletedCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mark-completed <nzo-id> [nzo-id...]",
		Short: jsonShort("Mark history entries as completed"),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return errors.New("provide at least one nzo-id")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			ids, missing, err := splitHistoryIDs(ctx, app.Client, args, true)
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				return missing
			}
			if err := app.Client.HistoryMarkCompleted(ctx, ids); err != nil {
				return err
			}

			var receipt any = fmt.Sprintf("Marked %s as completed", strings.Join(ids, ","))
			if app.Printer.JSON {
				receipt = map[string]any{"marked": ids}
			}
			return errors.Join(app.Printer.Print(receipt), missing)
		},
	}
	return cmd
}
