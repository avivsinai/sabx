package root

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/avivsinai/sabx/internal/sabapi"
)

func configCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: jsonShort("Read and update SABnzbd configuration"),
	}

	cmd.AddCommand(configGetCmd())
	cmd.AddCommand(configSetCmd())
	cmd.AddCommand(configDeleteCmd())
	cmd.AddCommand(configSetPauseCmd())
	cmd.AddCommand(configRotateAPIKeyCmd())
	cmd.AddCommand(configRotateNZBKeyCmd())
	cmd.AddCommand(configRegenerateCertsCmd())
	cmd.AddCommand(configCreateBackupCmd())
	cmd.AddCommand(configPurgeLogsCmd())
	cmd.AddCommand(configResetDefaultCmd())
	return cmd
}

func configGetCmd() *cobra.Command {
	var key string
	cmd := &cobra.Command{
		Use:   "get <section>",
		Short: jsonShort("Fetch configuration values"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			section := args[0]
			app, err := getApp(cmd)
			if err != nil {
				return err
			}

			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			cfg, err := app.Client.ConfigGet(ctx, section, key)
			if err != nil {
				return err
			}

			return app.Printer.Print(cfg)
		},
	}
	cmd.Flags().StringVar(&key, "key", "", "Specific keyword within the section")
	return cmd
}

func configSetCmd() *cobra.Command {
	var name string
	var entries []string
	cmd := &cobra.Command{
		Use:   "set <section>",
		Short: jsonShort("Set configuration values"),
		Long:  appendJSONLong("Sets configuration values. SABnzbd replaces a value that it does not accept, for example with the default, and reports success. The output then names the key, and with --json it is in not_stored_as_sent. On/off settings accept only 1 and 0."),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(entries) == 0 {
				return errors.New("provide at least one --set key=value pair")
			}
			section := args[0]
			if name == "" && slices.Contains(sabapi.NamedSections, section) {
				return fmt.Errorf("section %s holds named items; provide --name", section)
			}
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			props := map[string]string{}
			keys := []string{} // the output has no values: they can be secrets
			var mismatches []sabapi.ConfigMismatch
			for _, entry := range entries {
				parts := strings.SplitN(entry, "=", 2)
				if len(parts) != 2 {
					return fmt.Errorf("invalid --set entry %q", entry)
				}
				key := strings.TrimSpace(parts[0])
				val := strings.TrimSpace(parts[1])
				if key == "" {
					return fmt.Errorf("invalid key in --set entry %q", entry)
				}
				keys = append(keys, key)
				if name != "" {
					props[key] = val
					continue
				}
				values := url.Values{}
				values.Set("keyword", key)
				values.Add("value", val)
				found, err := app.Client.ConfigSet(ctx, section, "", values)
				if err != nil {
					return err
				}
				mismatches = append(mismatches, found...)
			}
			if name != "" {
				if mismatches, err = app.Client.ConfigUpdate(ctx, section, name, props); err != nil {
					return err
				}
			}

			if app.Printer.JSON {
				payload := map[string]any{"section": section, "name": name, "applied": keys}
				return app.Printer.Print(withMismatches(payload, mismatches))
			}
			return app.Printer.Print(configReceipt("Config updated", mismatches))
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Existing item to change (required for servers, rss, categories, sorters)")
	cmd.Flags().StringArrayVar(&entries, "set", nil, "Key=value pairs (repeat for multiple keys)")
	return cmd
}

// configReceipt adds to text what SABnzbd did not store as sent.
func configReceipt(text string, mismatches []sabapi.ConfigMismatch) string {
	for i, mismatch := range mismatches {
		separator := "; "
		if i == 0 {
			separator = ", but "
		}
		text += separator + mismatch.String()
	}
	return text
}

// withMismatches adds the same to a --json payload.
func withMismatches(payload map[string]any, mismatches []sabapi.ConfigMismatch) map[string]any {
	if len(mismatches) > 0 {
		payload["not_stored_as_sent"] = mismatches
	}
	return payload
}

func configDeleteCmd() *cobra.Command {
	var name string
	cmd := &cobra.Command{
		Use:   "delete <section>",
		Short: jsonShort("Delete a named configuration item"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			section := args[0]
			if name == "" {
				return errors.New("--name is required")
			}
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			if err := app.Client.ConfigDeleteItem(ctx, section, name); err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"section": section, "name": name})
			}
			return app.Printer.Print("Config deleted")
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Item to delete (servers, rss, categories, sorters)")
	return cmd
}

func configSetPauseCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set-pause <minutes>",
		Short: jsonShort("Schedule SABnzbd to resume after the given minutes"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			minutes, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid minutes: %w", err)
			}
			if minutes < 0 {
				return errors.New("minutes must be >= 0")
			}

			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			if err := app.Client.ConfigSetPause(ctx, minutes); err != nil {
				return err
			}

			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"minutes": minutes})
			}
			return app.Printer.Print(fmt.Sprintf("Queue will resume in %d minute(s)", minutes))
		},
	}
	return cmd
}

func configRotateAPIKeyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rotate-api-key",
		Short: jsonShort("Generate a new SABnzbd API key"),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			key, err := app.Client.ConfigRotateAPIKey(ctx)
			if err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"api_key": key})
			}
			return app.Printer.Print(fmt.Sprintf("New API key: %s", key))
		},
	}
	return cmd
}

func configRotateNZBKeyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rotate-nzb-key",
		Short: jsonShort("Generate a new SABnzbd NZB key"),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			nzbKey, err := app.Client.ConfigRotateNZBKey(ctx)
			if err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"nzb_key": nzbKey})
			}
			return app.Printer.Print(fmt.Sprintf("New NZB key: %s", nzbKey))
		},
	}
	return cmd
}

func configRegenerateCertsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "regenerate-certs",
		Short: jsonShort("Regenerate default HTTPS certificates"),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			regenerated, err := app.Client.ConfigRegenerateCertificates(ctx)
			if err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"regenerated": regenerated})
			}
			if regenerated {
				return app.Printer.Print("Certificates regenerated; restart required")
			}
			return app.Printer.Print("Certificates unchanged (custom paths in use)")
		},
	}
	return cmd
}

func configCreateBackupCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "backup",
		Short: jsonShort("Create a SABnzbd configuration backup"),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			success, path, err := app.Client.ConfigCreateBackup(ctx)
			if err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"success": success, "path": path})
			}
			if success {
				return app.Printer.Print(fmt.Sprintf("Backup saved to %s", path))
			}
			return app.Printer.Print("No backup created")
		},
	}
	return cmd
}

func configPurgeLogsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "purge-logs",
		Short: jsonShort("Purge historical SABnzbd log files"),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			if err := app.Client.ConfigPurgeLogFiles(ctx); err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"purged": true})
			}
			return app.Printer.Print("Purged SABnzbd log files")
		},
	}
	return cmd
}

func configResetDefaultCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reset-default <keyword> [keyword...]",
		Short: jsonShort("Reset misc configuration keys back to defaults"),
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return errors.New("provide one or more keywords")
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

			if err := app.Client.ConfigSetDefault(ctx, args); err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"reset": args})
			}
			return app.Printer.Print(fmt.Sprintf("Reset %s to defaults", strings.Join(args, ",")))
		},
	}
	return cmd
}
