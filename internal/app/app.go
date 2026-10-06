package app

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/internal/flood"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/session"
)

// Options reúne o destino do log e a sessão do tdl.
// O config.json sai de config.FromFile, no diretório de trabalho.
type Options struct {
	Log     io.Writer
	Session session.Options
}

// Core é o que os módulos seguintes chamam.
type Core struct {
	Log     log.Logger
	Config  config.Config
	session session.Options
}

// Open lê config.json no diretório de trabalho e cria o log.
// Log nil escreve em os.Stderr.
// Arquivo ausente usa o default de config.FromFile. JSON inválido ou max abaixo de 1 devolvem o erro de config.FromFile.
func Open(opt Options) (*Core, error) {
	w := opt.Log
	if w == nil {
		w = os.Stderr
	}
	cfg, err := config.FromFile()
	if err != nil {
		return nil, err
	}
	ready, err := config.NewConfig(cfg)
	if err != nil {
		return nil, err
	}
	return &Core{
		Log:     log.New(w),
		Config:  *ready,
		session: opt.Session,
	}, nil
}

// Wait dorme min(requested, 30s).
func (c *Core) Wait(ctx context.Context, requested time.Duration) error {
	return flood.Wait(ctx, requested)
}

// Run abre a sessão já gravada e chama fn.
func (c *Core) Run(ctx context.Context, fn func(context.Context, *telegram.Client) error) error {
	return session.Run(ctx, c.session, fn)
}
