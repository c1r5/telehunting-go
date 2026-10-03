package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/nxxhx/telehunting-go/core/session"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const usageText = "uso: tghunt status [--dir DIR] [--namespace NAME] [--json]\nuso: tghunt scan [--dir DIR] [--namespace NAME] --seed-channel=ALVO\n"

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
	var asJSON bool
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
			}, asJSON)
			if err != nil {
				return &runError{err: err}
			}
			return nil
		},
	}
	status.Flags().StringVar(&dir, "dir", "", "diretório do bolt")
	status.Flags().StringVar(&namespace, "namespace", "", "namespace da sessão")
	status.Flags().BoolVar(&asJSON, "json", false, "imprime a conta em JSON")
	root.AddCommand(status)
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
	var run *runError
	if errors.As(err, &run) {
		fmt.Fprintf(stderr, "%s\n", run.Error())
		return 1
	}
	fmt.Fprint(stderr, usageText)
	return 1
}

func runStatus(ctx context.Context, stdout io.Writer, opt session.Options, asJSON bool) error {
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
		if unauthorized(err) && !asJSON {
			return writeText(stdout, account{}, false)
		}
		return err
	}
	username, _ := user.GetUsername()
	first, _ := user.GetFirstName()
	last, _ := user.GetLastName()
	phone, _ := user.GetPhone()
	a := account{
		ID:        user.ID,
		Username:  username,
		FirstName: first,
		LastName:  last,
		Phone:     phone,
		Bot:       user.Bot,
	}
	if asJSON {
		return writeAccount(stdout, a)
	}
	return writeText(stdout, a, true)
}

func unauthorized(err error) bool {
	return strings.Contains(err.Error(), "sessão não autorizada")
}

func writeText(w io.Writer, a account, active bool) error {
	_, err := io.WriteString(w, formatText(a, active, terminal(w)))
	return err
}

func formatText(a account, active, color bool) string {
	state, code := "inactive", "31"
	if active {
		state, code = "active", "32"
	}
	var b strings.Builder
	b.WriteString("Session status: ")
	b.WriteString(paint(state, code, color))
	b.WriteByte('\n')
	b.WriteString("Username: ")
	b.WriteString(a.Username)
	b.WriteByte('\n')
	b.WriteString("UserID: ")
	if active {
		b.WriteString(strconv.FormatInt(a.ID, 10))
	}
	b.WriteByte('\n')
	return b.String()
}

func writeAccount(w io.Writer, a account) error {
	raw, err := formatAccount(a, terminal(w))
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

func formatAccount(a account, color bool) ([]byte, error) {
	fields := []struct {
		key  string
		val  any
		code string
	}{
		{key: "id", val: a.ID, code: "33"},
		{key: "username", val: a.Username, code: "32"},
		{key: "first_name", val: a.FirstName, code: "32"},
		{key: "last_name", val: a.LastName, code: "32"},
		{key: "phone", val: a.Phone, code: "32"},
		{key: "bot", val: a.Bot, code: "35"},
	}

	encoded := make([]string, len(fields))
	width := 0
	for i, field := range fields {
		raw, err := json.Marshal(field.val)
		if err != nil {
			return nil, err
		}
		encoded[i] = string(raw)
		if len(field.key) > width {
			width = len(field.key)
		}
	}

	var b strings.Builder
	b.WriteString("{\n")
	for i, field := range fields {
		key := `"` + field.key + `"`
		val := encoded[i]
		pad := strings.Repeat(" ", width-len(field.key)+1)
		b.WriteString("  ")
		b.WriteString(paint(key, "36", color))
		b.WriteByte(':')
		b.WriteString(pad)
		b.WriteString(paint(val, field.code, color))
		if i < len(fields)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return []byte(b.String()), nil
}

func paint(s, code string, color bool) string {
	if !color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func terminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}
