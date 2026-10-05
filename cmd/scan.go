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
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/internal/app"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/nxxhx/telehunting-go/internal/session"
	"github.com/spf13/cobra"
)

func newScan(stdout, stderr io.Writer, dir, namespace *string, setup func(int, string, *telegram.Options)) *cobra.Command {
	var seeds []string
	var depth int
	var output string
	var messagesLimit int
	var keywordFlags []string
	var command *cobra.Command
	command = &cobra.Command{
		Use:           "scan",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if depth < 1 || len(seeds) == 0 {
				return errUsage
			}
			over := scan.Override{}
			if command.Flags().Changed("messages-limit") {
				if messagesLimit < 1 {
					return errUsage
				}
				over.Max = messagesLimit
			}
			if command.Flags().Changed("keyword") {
				over.HasKeywords = true
				over.Keywords = splitKeywords(keywordFlags)
			}
			lg := log.New(stderr)
			start := fmt.Sprintf("scan | depth: %d | sementes: %d", depth, len(seeds))
			if output != "" {
				start += " | output: " + output
			}
			lg.Info(start)
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			report, err := scan.Run(ctx, app.Options{
				Dir: ".",
				Log: stderr,
				Session: session.Options{
					Dir:       *dir,
					Namespace: *namespace,
					Setup:     setup,
				},
			}, seeds, depth, over)
			if err != nil {
				return &runError{err: err}
			}
			if err := writeReport(stdout, output, report); err != nil {
				return &runError{err: err}
			}
			if output != "" {
				lg.Info("arquivo gravado: " + output)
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

func splitKeywords(values []string) []string {
	out := []string{}
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}
