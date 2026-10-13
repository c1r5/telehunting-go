package cmd

import (
	"fmt"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/spf13/cobra"
)

func newMonitor(stdout io.Writer, sessionPath *string, verbose *bool, setup func(int, string, *telegram.Options)) *cobra.Command {
	command := &cobra.Command{
		Use:           "monitor",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			fmt.Fprint(command.ErrOrStderr(), usageText)
			return nil
		},
	}
	command.AddCommand(newMonitorAdd(verbose))
	command.AddCommand(newMonitorStatus(verbose))
	command.AddCommand(newMonitorRun(stdout, sessionPath, verbose, setup))
	return command
}
