package auth

import (
	"github.com/nxxhx/telehunting-go/internal/module"
	"github.com/spf13/cobra"
)

// Module é o comando auth e seus subcomandos.
type Module struct {
	command *cobra.Command
}

// NewModule monta o comando. Faltar Telegram ou Logger é erro de montagem e dá panic.
func NewModule(opts module.ModuleOptions) *Module {
	if err := opts.Require(module.FieldTelegram, module.FieldLogger); err != nil {
		panic(err)
	}
	svc := newService(opts)
	command := &cobra.Command{
		Use:           "auth",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
	}
	command.AddCommand(newStatus(svc))
	return &Module{command: command}
}

func (m *Module) Command() *cobra.Command { return m.command }
