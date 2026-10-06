package cmd

import (
	"errors"
	"fmt"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/spf13/cobra"
)

const usageText = "uso: tghunt status [--dir DIR] [--namespace NAME] [--json]\nuso: tghunt scan [--dir DIR] [--namespace NAME] --depth N --seed-channel=ALVO [--messages-limit N] [--keyword LISTA] [--rate-limit DUR] [--continue] [-o FILE]\n"

var errUsage = errors.New("usage")

type runError struct{ err error }

func (e *runError) Error() string { return e.err.Error() }

func (e *runError) Unwrap() error { return e.err }

// Execute despacha os argumentos do tghunt.
// setup nil deixa o resolver do cliente. O teste aponta o cluster.
func Execute(args []string, stdout, stderr io.Writer, setup func(appID int, appHash string, opts *telegram.Options)) int {
	var dir, namespace string
	var help bool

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
	root.AddCommand(newStatus(stdout, &dir, &namespace, setup))
	root.AddCommand(newScan(stdout, stderr, &dir, &namespace, setup))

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
