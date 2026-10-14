package module

import (
	"fmt"

	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/log"
)

// ModuleOptions reúne as dependências que todo módulo pode receber.
// Campo nil é dependência que o módulo não usa. O módulo que precisa dele falha na montagem.
type ModuleOptions struct {
	Client   *telegram.TelegramClient
	Telegram *telegram.Service
	Database *database.Provider
	Logger   log.Logger
}

type Field string

const (
	FieldClient   Field = "client"
	FieldTelegram Field = "telegram"
	FieldDatabase Field = "database"
	FieldLogger   Field = "logger"
)

// Require devolve o nome do primeiro campo ausente entre os pedidos.
// Campo fora da lista não é conferido.
func (o ModuleOptions) Require(fields ...Field) error {
	for _, field := range fields {
		var missing bool
		switch field {
		case FieldClient:
			missing = o.Client == nil
		case FieldTelegram:
			missing = o.Telegram == nil
		case FieldDatabase:
			missing = o.Database == nil
		case FieldLogger:
			missing = o.Logger == nil
		default:
			return fmt.Errorf("campo %s desconhecido", field)
		}
		if missing {
			return fmt.Errorf("módulo sem %s", field)
		}
	}
	return nil
}
