package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core"
	"github.com/nxxhx/telehunting-go/core/session"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
)

func newScan(stdout, stderr io.Writer, dir, namespace *string, setup func(int, string, *telegram.Options)) *cobra.Command {
	var seeds []string
	var depth int
	command := &cobra.Command{
		Use:           "scan",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if depth < 1 || len(seeds) == 0 {
				return errUsage
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			report, err := scan.Run(ctx, core.Options{
				Dir: ".",
				Log: stderr,
				Session: session.Options{
					Dir:       *dir,
					Namespace: *namespace,
					Setup:     setup,
				},
			}, seeds, depth)
			if err != nil {
				return &runError{err: err}
			}
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(report); err != nil {
				return &runError{err: err}
			}
			if report.Valid == 0 {
				return &runError{err: errors.New("nenhuma semente válida")}
			}
			return nil
		},
	}
	command.Flags().IntVar(&depth, "depth", 0, "nível máximo, inclusive")
	command.Flags().StringArrayVar(&seeds, "seed-channel", nil, "url ou id do canal")
	command.Flags().StringVar(dir, "dir", "", "diretório do bolt")
	command.Flags().StringVar(namespace, "namespace", "", "namespace da sessão")
	return command
}
