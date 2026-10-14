package cmd

import (
	"errors"
	"fmt"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	coretelegram "github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/auth"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/module"
	"github.com/nxxhx/telehunting-go/internal/monitor"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
)

const usageText = "uso: tghunt [-v] auth status [--session PATH] [--json]\nuso: tghunt [-v] scan [--session PATH] --depth N --seed-channel=ALVO [--rate-limit DUR] [--continue] [-o FILE]\nuso: tghunt [-v] monitor add ALVO\nuso: tghunt [-v] monitor status\nuso: tghunt [-v] monitor run [--session PATH]\n"

var errUsage = errors.New("usage")

type runError struct{ err error }

func (e *runError) Error() string { return e.err.Error() }

func (e *runError) Unwrap() error { return e.err }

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
	authModule := auth.NewModule(opts)
	scanModule := scan.NewModule(opts)
	monitorModule := monitor.NewModule(opts, scanModule.Service())

	root := &cobra.Command{
		Use:           "tghunt",
		SilenceUsage:  true,
		SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
		RunE: func(*cobra.Command, []string) error { return errUsage },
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
	root.AddCommand(withUsage(runErrors(authModule.Command())))
	root.AddCommand(runErrors(scanModule.Command()))
	root.AddCommand(withUsage(runErrors(monitorModule.Command())))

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
	if err == nil {
		return 0
	}
	var field *config.FieldError
	if errors.As(err, &field) {
		fmt.Fprintf(stderr, "%s\n", field.Error())
		return 1
	}
	var run *runError
	if errors.As(err, &run) {
		fmt.Fprintf(stderr, "%s\n", run.Error())
		return 1
	}
	fmt.Fprint(stderr, usageText)
	return 1
}

// withUsage faz o comando pai sem subcomando imprimir o uso e sair 0.
func withUsage(command *cobra.Command) *cobra.Command {
	command.RunE = func(command *cobra.Command, _ []string) error {
		fmt.Fprint(command.ErrOrStderr(), usageText)
		return nil
	}
	return command
}

// runErrors embrulha em runError o erro devolvido pelo RunE de cada comando da árvore.
// FieldError passa como está. Erro de argumento e de flag acontece antes do RunE e vira uso.
func runErrors(command *cobra.Command) *cobra.Command {
	if run := command.RunE; run != nil {
		command.RunE = func(command *cobra.Command, args []string) error {
			err := run(command, args)
			var field *config.FieldError
			if err == nil || errors.As(err, &field) {
				return err
			}
			return &runError{err: err}
		}
	}
	for _, child := range command.Commands() {
		runErrors(child)
	}
	return command
}
