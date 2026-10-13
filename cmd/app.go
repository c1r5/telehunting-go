package cmd

import (
	"errors"
	"fmt"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core/config"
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
	var session string
	var help bool
	var verbose bool

	root := &cobra.Command{
		Use:           "tghunt",
		SilenceUsage:  true,
		SilenceErrors: true,
		CompletionOptions: cobra.CompletionOptions{
			DisableDefaultCmd: true,
		},
		RunE: func(*cobra.Command, []string) error { return errUsage },
	}
	root.SetHelpFunc(func(*cobra.Command, []string) { help = true })
	root.SetHelpCommand(&cobra.Command{
		Use:    "help",
		Hidden: true,
		RunE:   func(*cobra.Command, []string) error { return errUsage },
	})
	root.SetFlagErrorFunc(func(*cobra.Command, error) error { return errUsage })
	root.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "mostra o log")
	root.AddCommand(newAuth(stdout, &session, setup))
	root.AddCommand(newScan(stdout, stderr, &session, &verbose, setup))
	root.AddCommand(newMonitor(stdout, &session, &verbose, setup))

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
