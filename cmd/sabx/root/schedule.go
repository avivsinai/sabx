package root

import (
	"errors"

	"github.com/spf13/cobra"
)

// scheduleCmd refuses every use, so that an old script does not take a missing
// command for a missing extension.
func scheduleCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "schedule",
		Short:              "Not supported: use the SABnzbd web UI",
		Hidden:             true,
		Args:               cobra.ArbitraryArgs,
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
		Annotations:        map[string]string{"skipPersistent": "true"},
		RunE: func(*cobra.Command, []string) error {
			return errors.New("sabx cannot manage schedules; use Config > Scheduling in the SABnzbd web UI, and `sabx config get misc --key schedlines` to read them")
		},
	}
}
