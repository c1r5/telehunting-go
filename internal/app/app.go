package app

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/internal/config"
	"github.com/nxxhx/telehunting-go/internal/flood"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/session"
)

// Options reúne o diretório do config.json, o destino do log e a sessão do tdl.
type Options struct {
	Dir     string
	Log     io.Writer
	Session session.Options
}

// Core é o que os módulos seguintes chamam.
type Core struct {
	Log     log.Logger
	Config  config.Config
	session session.Options
}

// Open lê config.json em Dir e cria o log.
// Dir vazio vale ".". Log nil escreve em os.Stderr.
// Arquivo ausente usa o default de config.Load. JSON inválido ou max abaixo de 1 devolvem o erro de config.Load.
func Open(opt Options) (*Core, error) {
	w := opt.Log
	if w == nil {
		w = os.Stderr
	}
	dir := opt.Dir
	if dir == "" {
		dir = "."
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	return &Core{
		Log:     log.New(w),
		Config:  cfg,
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
