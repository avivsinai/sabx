package root

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

func rssCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rss",
		Short: jsonShort("Manage SABnzbd RSS feeds"),
	}

	cmd.AddCommand(rssListCmd())
	cmd.AddCommand(rssAddCmd())
	cmd.AddCommand(rssSetCmd())
	cmd.AddCommand(rssDeleteCmd())
	cmd.AddCommand(rssRunCmd())
	return cmd
}

func rssListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: jsonShort("List configured RSS feeds"),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			items, err := app.Client.ConfigItems(ctx, "rss")
			if err != nil {
				return err
			}
			feeds := parseRSSFeeds(items)
			if app.Printer.JSON {
				return app.Printer.Print(feeds)
			}
			headers := []string{"Name", "URL", "Category", "Priority", "Enabled"}
			rows := make([][]string, 0, len(feeds))
			for _, feed := range feeds {
				rows = append(rows, []string{feed.Name, feed.URL, feed.Category, feed.Priority, fmt.Sprintf("%v", feed.Enabled)})
			}
			if err := app.Printer.Table(headers, rows); err != nil {
				return err
			}
			return app.Printer.Print(fmt.Sprintf("%d feeds", len(feeds)))
		},
	}
	return cmd
}

func rssAddCmd() *cobra.Command {
	var urlStr string
	var category string
	var priority string
	var enabled bool

	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: jsonShort("Create a new RSS feed"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if urlStr == "" {
				return errors.New("--url is required")
			}
			name := args[0]
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			values := url.Values{}
			values.Set("uri", urlStr)
			if category != "" {
				values.Set("cat", category)
			}
			if priority != "" {
				values.Set("priority", priority)
			}
			values.Set("enable", boolToFlag(enabled))

			mismatches, err := app.Client.ConfigSet(ctx, "rss", name, values)
			if err != nil {
				return err
			}
			return app.Printer.Print(configReceipt(fmt.Sprintf("RSS feed %s created", name), mismatches))
		},
	}

	cmd.Flags().StringVar(&urlStr, "url", "", "Feed URL")
	cmd.Flags().StringVar(&category, "cat", "", "Category to assign")
	cmd.Flags().StringVar(&priority, "priority", "", "Priority override")
	cmd.Flags().BoolVar(&enabled, "enabled", true, "Enable the feed")
	return cmd
}

func rssSetCmd() *cobra.Command {
	var entries []string
	cmd := &cobra.Command{
		Use:   "set <name>",
		Short: jsonShort("Update feed properties"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(entries) == 0 {
				return errors.New("provide at least one --set key=value pair")
			}
			name := args[0]
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()

			props := make(map[string]string)
			for _, entry := range entries {
				parts := strings.SplitN(entry, "=", 2)
				if len(parts) != 2 {
					return fmt.Errorf("invalid pair %q", entry)
				}
				props[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
			}

			mismatches, err := app.Client.ConfigUpdate(ctx, "rss", name, props)
			if err != nil {
				return err
			}

			if app.Printer.JSON {
				return app.Printer.Print(withMismatches(map[string]any{"name": name, "updated": slices.Sorted(maps.Keys(props))}, mismatches))
			}
			return app.Printer.Print(configReceipt("RSS feed updated", mismatches))
		},
	}

	cmd.Flags().StringArrayVar(&entries, "set", nil, "Key=value pairs to set (uri, cat, pp, script, priority, enable)")
	return cmd
}

func rssDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: jsonShort("Delete an RSS feed"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()
			if err := app.Client.ConfigDeleteItem(ctx, "rss", name); err != nil {
				return err
			}
			return app.Printer.Print("RSS feed deleted")
		},
	}
	return cmd
}

func rssRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run [name]",
		Short: jsonShort("Run RSS fetch now"),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var name string
			if len(args) == 1 {
				name = args[0]
			}
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()
			if err := app.Client.RSSNow(ctx, name); err != nil {
				return err
			}
			if name == "" {
				return app.Printer.Print("Triggered RSS for all feeds")
			}
			return app.Printer.Print(fmt.Sprintf("Triggered RSS for %s", name))
		},
	}
	return cmd
}

// parseRSSFeeds attempts to normalise SABnzbd rss config payloads.
type rssFeed struct {
	Name     string            `json:"name"`
	URL      string            `json:"url"`
	Category string            `json:"category"`
	Priority string            `json:"priority"`
	Enabled  bool              `json:"enabled"`
	Raw      map[string]string `json:"raw"`
}

func parseRSSFeeds(items []map[string]any) []rssFeed {
	feeds := make([]rssFeed, 0, len(items))
	for _, item := range items {
		feeds = append(feeds, rssFeedFrom("", item))
	}
	return feeds
}

func rssFeedFrom(defaultName string, payload any) rssFeed {
	feed := rssFeed{Raw: map[string]string{}}
	if defaultName != "" {
		feed.Name = defaultName
	}
	switch v := payload.(type) {
	case map[string]any:
		for key, value := range v {
			strVal := fmt.Sprintf("%v", value)
			feed.Raw[key] = strVal
			switch strings.ToLower(key) {
			case "name":
				feed.Name = strVal
			case "uri", "url":
				// URI can be a string or array of strings
				switch uriVal := value.(type) {
				case []any:
					if len(uriVal) > 0 {
						feed.URL = fmt.Sprintf("%v", uriVal[0])
					}
				case string:
					feed.URL = uriVal
				default:
					feed.URL = strVal
				}
			case "cat", "category":
				feed.Category = strVal
			case "priority", "prio":
				feed.Priority = strVal
			case "enable", "enabled":
				// Can be int (1/0) or string ("1"/"0"/"true"/"false")
				switch enableVal := value.(type) {
				case float64:
					feed.Enabled = enableVal != 0
				case int:
					feed.Enabled = enableVal != 0
				case bool:
					feed.Enabled = enableVal
				default:
					feed.Enabled = isTruthy(strVal)
				}
			}
		}
	}
	return feed
}

func boolToFlag(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func isTruthy(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
