package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type account struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Phone     string `json:"phone"`
	Bot       bool   `json:"bot"`
}

func newStatus(stdout io.Writer, sessionPath *string, setup func(int, string, *gotd.Options)) *cobra.Command {
	var asJSON bool
	var command *cobra.Command
	command = &cobra.Command{
		Use:           "status",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg := &config.Config{}
			if command.Flags().Changed("session") {
				cfg.Flag.Session = sessionPath
			}
			if command.Flags().Changed("json") {
				v := asJSON
				cfg.Flag.JSON = &v
			}
			cfg, err := config.FromFlags(cfg)
			if err != nil {
				return err
			}
			cfg, err = config.NewConfig(cfg)
			if err != nil {
				return err
			}
			err = runStatus(context.Background(), stdout, cfg, setup)
			if err != nil {
				return &runError{err: err}
			}
			return nil
		},
	}
	command.Flags().StringVar(sessionPath, "session", "", "caminho do bolt")
	command.Flags().BoolVar(&asJSON, "json", false, "imprime a conta em JSON")
	return command
}

func runStatus(ctx context.Context, stdout io.Writer, cfg *config.Config, setup func(int, string, *gotd.Options)) error {
	client := telegram.NewTelegramClient(log.New(nil), setup)
	client.Configure(telegram.Options{Path: cfg.Session, Flood: cfg.RateLimit})
	var user *tg.User
	err := client.WithClient(ctx, func(ctx context.Context) error {
		users, err := client.API().UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUserSelf{}})
		if err != nil {
			return err
		}
		for _, u := range users {
			if self, ok := u.(*tg.User); ok {
				user = self
				return nil
			}
		}
		return fmt.Errorf("conta ausente")
	})
	if err != nil {
		if unauthorized(err) && !cfg.JSON {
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
	if cfg.JSON {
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
