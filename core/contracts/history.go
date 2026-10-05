package contracts

import (
	"context"

	"github.com/nxxhx/telehunting-go/core/models"
)

// History lê as mensagens cruas de um chat.
// source é o nome de exibição. limit é o máximo de mensagens aceitas.
type History interface {
	Read(ctx context.Context, source string, limit int, keywords []string, linksOnly bool) ([]models.RawMessage, error)
}
