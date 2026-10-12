package app

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/session"
	"github.com/nxxhx/telehunting-go/internal/flood"
	"github.com/nxxhx/telehunting-go/internal/log"
)

// Options reúne o destino do log e a sessão do tdl.
// Verbose segue para log.New. Falso descarta as linhas e mantém o writer.
type Options struct {
	Log     io.Writer
	Verbose bool
	Session session.Options
}

// Core é o que os módulos seguintes chamam.
type Core struct {
	Log     log.Logger
	Config  config.Config
	DB      *database.DB
	session session.Options
}

// Open cria o log e guarda a sessão.
// Log nil escreve em os.Stderr. A config de mensagem vem do banco, no runner.
func Open(opt Options) (*Core, error) {
	w := opt.Log
	if w == nil {
		w = os.Stderr
	}
	return &Core{
		Log:     log.New(w, log.WithVerbose(opt.Verbose)),
		session: opt.Session,
	}, nil
}

// Wait dorme min(requested, 30s).
func (c *Core) Wait(ctx context.Context, requested time.Duration) error {
	return flood.Wait(ctx, requested)
}

// Run abre a sessão já gravada e chama fn.
func (c *Core) Run(ctx context.Context, fn func(context.Context, session.Client) error) error {
	return session.Run(ctx, c.session, fn)
}
