package cmd

import (
	"errors"
	"fmt"
	"io"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/spf13/cobra"
)

const usageText = "uso: tghunt [-v] auth status [--session PATH] [--json]\nuso: tghunt [-v] scan [--session PATH] --depth N --seed-channel=ALVO [--rate-limit DUR] [--continue] [-o FILE]\nuso: tghunt [-v] monitor add ALVO\nuso: tghunt [-v] monitor status\nuso: tghunt [-v] monitor run [--session PATH]\n"

var errUsage = errors.New("usage")

type runError struct{ err error }

func (e *runError) Error() string { return e.err.Error() }

func (e *runError) Unwrap() error { return e.err }

// exitCode escreve o erro em stderr e devolve o código de saída.
// FieldError imprime o campo, runError imprime a mensagem e o resto imprime o uso.
func exitCode(stderr io.Writer, err error) int {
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

// withUsage faz o comando pai sem subcomando imprimir o uso e sair 0.
func withUsage(command *cobra.Command) *cobra.Command {
	command.RunE = func(command *cobra.Command, _ []string) error {
		fmt.Fprint(command.ErrOrStderr(), usageText)
		return nil
	}
	return command
}

// runErrors embrulha em runError o erro devolvido pelo RunE de cada comando da árvore.
// FieldError passa como está. Erro de argumento e de flag acontece antes do RunE e vira uso.
func runErrors(command *cobra.Command) *cobra.Command {
	if run := command.RunE; run != nil {
		command.RunE = func(command *cobra.Command, args []string) error {
			err := run(command, args)
			var field *config.FieldError
			if err == nil || errors.As(err, &field) {
				return err
			}
			return &runError{err: err}
		}
	}
	for _, child := range command.Commands() {
		runErrors(child)
	}
	return command
}
