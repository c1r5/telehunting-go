package app

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/flood"
	"github.com/nxxhx/telehunting-go/internal/log"
)

// Options reúne o destino do log e a sessão do tdl.
// Verbose segue para log.New. Falso descarta as linhas e mantém o writer.
type Options struct {
	Log     io.Writer
	Verbose bool
	Session telegram.Options
	Setup   telegram.Setup
}

// Core é o que os módulos seguintes chamam.
type Core struct {
	Log      log.Logger
	Config   config.Config
	DB       *database.DB
	Telegram *telegram.Service
	client   *telegram.TelegramClient
}

// Open cria o log e guarda a sessão.
// Log nil escreve em os.Stderr. A config de mensagem vem do banco, no runner.
func Open(opt Options) (*Core, error) {
	w := opt.Log
	if w == nil {
		w = os.Stderr
	}
	logger := log.New(w, log.WithVerbose(opt.Verbose))
	client := telegram.NewTelegramClient(logger, opt.Setup)
	client.Configure(opt.Session)
	return &Core{Log: logger, Telegram: telegram.NewService(client, logger), client: client}, nil
}

// Wait dorme min(requested, 30s).
func (c *Core) Wait(ctx context.Context, requested time.Duration) error {
	return flood.Wait(ctx, requested)
}

// Run abre a sessão já gravada e chama fn. As chamadas ao Telegram com o ctx de fn usam essa sessão.
func (c *Core) Run(ctx context.Context, fn func(context.Context) error) error {
	return c.client.WithClient(ctx, fn)
}
