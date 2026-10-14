package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
)

func newScan(stdout, stderr io.Writer, sessionPath *string, verbose *bool, setup func(int, string, *telegram.Options)) *cobra.Command {
	var seeds []string
	var depth int
	var output string
	var rateLimit string
	var resume bool
	var command *cobra.Command
	command = &cobra.Command{
		Use:           "scan",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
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
				cfg.Flag.Session = sessionPath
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
			if err := applyScanWindow(cfg, *verbose); err != nil {
				return err
			}
			lg := log.New(stderr, log.WithVerbose(*verbose))
			start := fmt.Sprintf("scan | depth: %d | sementes: %d", cfg.Depth, len(cfg.Seeds))
			if cfg.Output != "" {
				start += " | output: " + cfg.Output
			}
			lg.Info(start)
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			report, err := collectScan(scan.Run(&scan.Options{
				Context: ctx,
				Config:  cfg,
				Log:     stderr,
				Verbose: *verbose,
				Setup:   setup,
			}))
			if err != nil {
				return &runError{err: err}
			}
			if err := writeReport(stdout, cfg.Output, report); err != nil {
				return &runError{err: err}
			}
			if cfg.Output != "" {
				lg.Info("arquivo gravado: " + cfg.Output)
			}
			if report.Valid == 0 {
				return &runError{err: errors.New("nenhuma semente válida")}
			}
			return nil
		},
	}
	command.Flags().IntVar(&depth, "depth", 0, "nível máximo, inclusive")
	command.Flags().StringArrayVar(&seeds, "seed-channel", nil, "url ou id do canal")
	command.Flags().StringVar(&rateLimit, "rate-limit", "", "espera inicial do flood, em segundos")
	command.Flags().BoolVar(&resume, "continue", false, "retoma o último estado")
	command.Flags().StringVarP(&output, "output", "o", "", "arquivo JSON do relatório")
	command.Flags().StringVar(sessionPath, "session", "", "caminho do bolt")
	return command
}

func applyScanWindow(cfg *config.Config, verbose bool) error {
	db, err := database.NewProvider(log.New(os.Stderr, log.WithVerbose(verbose))).DB()
	if err != nil {
		return &runError{err: err}
	}
	row, words, err := database.ReadMonitorConfig(db)
	if err != nil {
		return err
	}
	cfg.LookbackSeconds = row.LookbackSeconds
	cfg.Messages.Keywords = append([]string(nil), words...)
	return nil
}

func collectScan(events <-chan scan.Event) (scan.Report, error) {
	var report scan.Report
	var terminalErr error
	terminal := false
	for event := range events {
		if terminal {
			return report, fmt.Errorf("evento recebido depois do término do scan")
		}
		switch event.Kind {
		case scan.EntryEvent, scan.LinkEvent:
			continue
		case scan.DoneEvent:
			report = event.Report
			terminal = true
		case scan.ErrorEvent:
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

func writeReport(stdout io.Writer, output string, report scan.Report) error {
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
