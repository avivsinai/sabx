package root

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

func categoriesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "categories",
		Short: jsonShort("Manage SABnzbd categories"),
	}

	cmd.AddCommand(categoriesListCmd())
	cmd.AddCommand(categoriesAddCmd())
	cmd.AddCommand(categoriesSetCmd())
	cmd.AddCommand(categoriesDeleteCmd())
	return cmd
}

func categoriesListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: jsonShort("List categories"),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()
			cats, err := app.Client.ConfigItems(ctx, "categories")
			if err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(map[string]any{"config": map[string]any{"categories": cats}})
			}
			headers := []string{"Name", "Dir", "Script", "Priority"}
			rows := make([][]string, 0, len(cats))
			for _, cat := range cats {
				rows = append(rows, []string{fmt.Sprint(cat["name"]), fmt.Sprint(cat["dir"]), fmt.Sprint(cat["script"]), fmt.Sprint(cat["priority"])})
			}
			if err := app.Printer.Table(headers, rows); err != nil {
				return err
			}
			return app.Printer.Print(fmt.Sprintf("%d categories", len(cats)))
		},
	}
	return cmd
}

func categoriesAddCmd() *cobra.Command {
	var dir string
	var script string
	var priority string

	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: jsonShort("Add a new category"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()
			values := url.Values{}
			if dir != "" {
				values.Set("dir", dir)
			}
			if script != "" {
				values.Set("script", script)
			}
			if priority != "" {
				values.Set("priority", priority)
			}
			mismatches, err := app.Client.ConfigSet(ctx, "categories", name, values)
			if err != nil {
				return err
			}
			return app.Printer.Print(configReceipt("Category added", mismatches))
		},
	}

	cmd.Flags().StringVar(&dir, "dir", "", "Download directory override")
	cmd.Flags().StringVar(&script, "script", "", "Post-processing script")
	cmd.Flags().StringVar(&priority, "priority", "", "Priority override")
	return cmd
}

func categoriesSetCmd() *cobra.Command {
	var entries []string
	cmd := &cobra.Command{
		Use:   "set <name>",
		Short: jsonShort("Update a category"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(entries) == 0 {
				return errors.New("provide at least one --set key=value pair")
			}
			props := make(map[string]string)
			for _, entry := range entries {
				parts := strings.SplitN(entry, "=", 2)
				if len(parts) != 2 {
					return fmt.Errorf("invalid pair %q", entry)
				}
				props[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
			}
			name := args[0]
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()
			mismatches, err := app.Client.ConfigUpdate(ctx, "categories", name, props)
			if err != nil {
				return err
			}
			if app.Printer.JSON {
				return app.Printer.Print(withMismatches(map[string]any{"category": name, "updated": props}, mismatches))
			}
			return app.Printer.Print(configReceipt("Category updated", mismatches))
		},
	}
	cmd.Flags().StringArrayVar(&entries, "set", nil, "Key=value pairs to update")
	return cmd
}

func categoriesDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: jsonShort("Delete a category"),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			app, err := getApp(cmd)
			if err != nil {
				return err
			}
			ctx, cancel := timeoutContext(cmd.Context())
			defer cancel()
			if err := app.Client.ConfigDeleteItem(ctx, "categories", name); err != nil {
				return err
			}
			return app.Printer.Print("Category deleted")
		},
	}
	return cmd
}
