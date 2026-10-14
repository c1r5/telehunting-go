package cmd

import (
	"fmt"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core/database"
	coretelegram "github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/auth"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/module"
	"github.com/nxxhx/telehunting-go/internal/monitor"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
)

// Execute despacha os argumentos do tghunt.
// setup nil deixa o resolver do cliente. O teste aponta o cluster.
func Execute(args []string, stdout, stderr io.Writer, setup func(appID int, appHash string, opts *telegram.Options)) int {
	var help bool
	var verbose bool

	logger := log.New(stderr)
	client := coretelegram.NewTelegramClient(logger, setup)
	opts := module.ModuleOptions{
		Client:   client,
		Telegram: coretelegram.NewService(client, logger),
		Database: database.NewProvider(logger),
		Logger:   logger,
	}
	scanModule := scan.NewModule(opts)
	monitorModule := monitor.NewModule(opts, scanModule.Service())
	authModule := auth.NewModule(opts)

	root := &cobra.Command{
		Use:           "tghunt",
		SilenceUsage:  true,
		SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
		RunE: func(*cobra.Command, []string) error { return errUsage },
		// -v e --session só têm valor depois do parse, por isso entram aqui e não na montagem.
		PersistentPreRunE: func(command *cobra.Command, _ []string) error {
			logger.SetVerbose(verbose)
			path := ""
			if flag := command.Flags().Lookup("session"); flag != nil {
				path = flag.Value.String()
			}
			client.Configure(coretelegram.Options{Path: path})
			return nil
		},
	}
	root.SetHelpFunc(func(*cobra.Command, []string) { help = true })
	root.SetHelpCommand(&cobra.Command{
		Use:    "help",
		Hidden: true,
		RunE:   func(*cobra.Command, []string) error { return errUsage },
	})
	root.SetFlagErrorFunc(func(*cobra.Command, error) error { return errUsage })
	root.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "mostra o log")
	root.AddCommand(
		withUsage(runErrors(authModule.Command())),
		runErrors(scanModule.Command()),
		withUsage(runErrors(monitorModule.Command())),
	)

	if args == nil {
		args = []string{}
	}
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	err := root.Execute()
	if help {
		fmt.Fprint(stderr, usageText)
		return 1
	}
	return exitCode(stderr, err)
}
