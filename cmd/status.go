package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/nxxhx/telehunting-go/core/session"
	"github.com/spf13/cobra"
)

const usageText = "uso: tghunt status [--dir DIR] [--namespace NAME]\n"

var errUsage = errors.New("usage")

type runError struct{ err error }

func (e *runError) Error() string { return e.err.Error() }

func (e *runError) Unwrap() error { return e.err }

type account struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Phone     string `json:"phone"`
	Bot       bool   `json:"bot"`
}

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

	status := &cobra.Command{
		Use:           "status",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			err := runStatus(context.Background(), stdout, session.Options{
				Dir:       dir,
				Namespace: namespace,
				Setup:     setup,
			})
			if err != nil {
				return &runError{err: err}
			}
			return nil
		},
	}
	status.Flags().StringVar(&dir, "dir", "", "diretório do bolt")
	status.Flags().StringVar(&namespace, "namespace", "", "namespace da sessão")
	root.AddCommand(status)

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
	var run *runError
	if errors.As(err, &run) {
		fmt.Fprintf(stderr, "%s\n", run.Error())
		return 1
	}
	fmt.Fprint(stderr, usageText)
	return 1
}

func runStatus(ctx context.Context, stdout io.Writer, opt session.Options) error {
	var user *tg.User
	err := session.Run(ctx, opt, func(ctx context.Context, client *telegram.Client) error {
		u, err := client.Self(ctx)
		if err != nil {
			return err
		}
		user = u
		return nil
	})
	if err != nil {
		return err
	}
	return writeAccount(stdout, user)
}

func writeAccount(w io.Writer, user *tg.User) error {
	username, _ := user.GetUsername()
	first, _ := user.GetFirstName()
	last, _ := user.GetLastName()
	phone, _ := user.GetPhone()
	raw, err := json.MarshalIndent(account{
		ID:        user.ID,
		Username:  username,
		FirstName: first,
		LastName:  last,
		Phone:     phone,
		Bot:       user.Bot,
	}, "", "  ")
	if err != nil {
		return err
	}
	_, err = w.Write(append(raw, '\n'))
	return err
}
