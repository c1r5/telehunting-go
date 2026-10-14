package scan

import (
	"context"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/log"
	"gorm.io/gorm"
)

// runner é o que uma execução do scan leva até o fim.
type runner struct {
	Log      log.Logger
	Config   config.Config
	DB       *gorm.DB
	Telegram *telegram.Service
	client   *telegram.TelegramClient
}

// Run abre a sessão já gravada e chama fn. As chamadas ao Telegram com o ctx de fn usam essa sessão.
func (r *runner) Run(ctx context.Context, fn func(context.Context) error) error {
	return r.client.WithClient(ctx, fn)
}
