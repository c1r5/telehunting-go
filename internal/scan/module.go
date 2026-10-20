package scan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/pkgs/module"
	"github.com/spf13/cobra"
)

// Module monta o comando scan e expõe o Service para o monitor.
type Module struct {
	service *Service
}

// NewModule entra em pânico sem cliente, Service do Telegram, banco ou logger.
func NewModule(opts module.ModuleOptions) *Module {
	if err := opts.Require(module.FieldClient, module.FieldTelegram, module.FieldDatabase, module.FieldLogger); err != nil {
		panic(err)
	}
	return &Module{service: newService(opts)}
}

func (m *Module) Service() *Service { return m.service }

func (m *Module) Command() *cobra.Command {
	var seeds []string
	var depth int
	var output string
	var rateLimit string
	var resume bool
	var session string
	var command *cobra.Command
	command = &cobra.Command{
		Use:           "scan",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			cfg := &config.Config{}
			if command.Flags().Changed("rate-limit") {
				v := rateLimit
				cfg.Flag.RateLimit = &v
			}
			if command.Flags().Changed("continue") {
				v := resume
				cfg.Flag.Continue = &v
			}
			if command.Flags().Changed("session") {
				cfg.Flag.Session = &session
			}
			if command.Flags().Changed("output") {
				v := output
				cfg.Flag.Output = &v
			}
			d := depth
			cfg.Flag.Depth = &d
			cfg.Flag.HasSeeds = true
			cfg.Flag.Seeds = append([]string(nil), seeds...)
			cfg, err := config.FromFlags(cfg)
			if err != nil {
				return err
			}
			cfg, err = config.NewConfig(cfg)
			if err != nil {
				return err
			}
			if err := m.service.window(cfg); err != nil {
				return err
			}
			lg := m.service.logger
			start := fmt.Sprintf("scan | depth: %d | sementes: %d", cfg.Depth, len(cfg.Seeds))
			if cfg.Output != "" {
				start += " | output: " + cfg.Output
			}
			lg.Info(start)
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			report, err := collect(m.service.Scan(ctx, Request{Config: cfg}))
			if err != nil {
				return err
			}
			if err := writeReport(command.OutOrStdout(), cfg.Output, report); err != nil {
				return err
			}
			if cfg.Output != "" {
				lg.Info("arquivo gravado: " + cfg.Output)
			}
			if report.Valid == 0 {
				return errors.New("nenhuma semente válida")
			}
			return nil
		},
	}
	command.Flags().IntVar(&depth, "depth", 0, "nível máximo, inclusive")
	command.Flags().StringArrayVar(&seeds, "seed-channel", nil, "url ou id do canal")
	command.Flags().StringVar(&rateLimit, "rate-limit", "", "espera inicial do flood, em segundos")
	command.Flags().BoolVar(&resume, "continue", false, "retoma o último estado")
	command.Flags().StringVarP(&output, "output", "o", "", "arquivo JSON do relatório")
	command.Flags().StringVar(&session, "session", "", "caminho do bolt")
	return command
}

func collect(events <-chan Event) (Report, error) {
	var report Report
	var terminalErr error
	terminal := false
	for event := range events {
		if terminal {
			return report, fmt.Errorf("evento recebido depois do término do scan")
		}
		switch event.Kind {
		case ResolvedEvent, EntryEvent, LinkEvent:
			continue
		case DoneEvent:
			report = event.Report
			terminal = true
		case ErrorEvent:
			report = event.Report
			terminalErr = event.Err
			if terminalErr == nil {
				terminalErr = errors.New("erro de scan sem causa")
			}
			terminal = true
		default:
			return report, fmt.Errorf("tipo de evento de scan inválido: %q", event.Kind)
		}
	}
	if !terminal {
		return report, errors.New("stream de scan terminou sem evento terminal")
	}
	return report, terminalErr
}

func writeReport(stdout io.Writer, output string, report Report) error {
	dst := stdout
	var file *os.File
	if output != "" {
		dir := filepath.Dir(output)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		f, err := os.Create(output)
		if err != nil {
			return err
		}
		file = f
		dst = f
	}
	enc := json.NewEncoder(dst)
	enc.SetIndent("", "  ")
	err := enc.Encode(report)
	if file != nil {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}
	return err
}
