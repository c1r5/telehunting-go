package monitor

import (
	"github.com/nxxhx/telehunting-go/internal/module"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
)

// Module monta o comando monitor com add, status e run.
type Module struct {
	service *Service
}

// NewModule entra em pânico sem cliente, banco ou logger.
// O run chama scanner a cada alvo.
func NewModule(opts module.ModuleOptions, scanner *scan.Service) *Module {
	if err := opts.Require(module.FieldClient, module.FieldDatabase, module.FieldLogger); err != nil {
		panic(err)
	}
	return &Module{service: newService(opts, scanner)}
}

func (m *Module) Command() *cobra.Command {
	command := &cobra.Command{
		Use:           "monitor",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
	}
	command.AddCommand(newAdd(m.service))
	command.AddCommand(newStatus(m.service))
	command.AddCommand(newRun(m.service))
	return command
}
