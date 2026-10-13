package cmd

import (
	"fmt"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/spf13/cobra"
)

func newAuth(stdout io.Writer, sessionPath *string, setup func(int, string, *telegram.Options)) *cobra.Command {
	command := &cobra.Command{
		Use:           "auth",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			fmt.Fprint(command.ErrOrStderr(), usageText)
			return nil
		},
	}
	command.AddCommand(newStatus(stdout, sessionPath, setup))
	return command
}
