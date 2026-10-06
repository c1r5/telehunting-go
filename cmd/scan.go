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
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
)

func newScan(stdout, stderr io.Writer, dir, namespace *string, setup func(int, string, *telegram.Options)) *cobra.Command {
	var seeds []string
	var depth int
	var output string
	var messagesLimit int
	var keywordFlags []string
	var rateLimit string
	var resume bool
	var command *cobra.Command
	command = &cobra.Command{
		Use:           "scan",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := config.FromFile()
			if err != nil {
				return err
			}
			if command.Flags().Changed("messages-limit") {
				v := messagesLimit
				cfg.Flag.MessagesLimit = &v
			}
			if command.Flags().Changed("keyword") {
				cfg.Flag.HasKeywords = true
				cfg.Flag.Keywords = append([]string(nil), keywordFlags...)
			}
			if command.Flags().Changed("rate-limit") {
				v := rateLimit
				cfg.Flag.RateLimit = &v
			}
			if command.Flags().Changed("continue") {
				v := resume
				cfg.Flag.Continue = &v
			}
			if command.Flags().Changed("dir") {
				cfg.Flag.Dir = dir
			}
			if command.Flags().Changed("namespace") {
				cfg.Flag.Namespace = namespace
			}
			if command.Flags().Changed("output") {
				v := output
				cfg.Flag.Output = &v
			}
			d := depth
			cfg.Flag.Depth = &d
			cfg.Flag.HasSeeds = true
			cfg.Flag.Seeds = append([]string(nil), seeds...)
			cfg, err = config.FromFlags(cfg)
			if err != nil {
				return err
			}
			cfg, err = config.NewConfig(cfg)
			if err != nil {
				return err
			}
			lg := log.New(stderr)
			start := fmt.Sprintf("scan | depth: %d | sementes: %d", cfg.Depth, len(cfg.Seeds))
			if cfg.Output != "" {
				start += " | output: " + cfg.Output
			}
			lg.Info(start)
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			report, err := scan.Run(ctx, cfg, stderr, setup)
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
	command.Flags().IntVar(&messagesLimit, "messages-limit", 0, "máximo de mensagens aceitas")
	command.Flags().StringArrayVar(&keywordFlags, "keyword", nil, "palavras do filtro, separadas por vírgula")
	command.Flags().StringVar(&rateLimit, "rate-limit", "", "espera inicial do flood, em segundos")
	command.Flags().BoolVar(&resume, "continue", false, "retoma o último estado")
	command.Flags().StringVarP(&output, "output", "o", "", "arquivo JSON do relatório")
	command.Flags().StringVar(dir, "dir", "", "diretório do bolt")
	command.Flags().StringVar(namespace, "namespace", "", "namespace da sessão")
	return command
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
