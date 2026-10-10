package contracts

import (
	"context"

	"github.com/nxxhx/telehunting-go/core/model"
)

// History lê as mensagens de um chat a partir de since, em unix segundos.
// source é o nome de exibição. keywords escolhe o texto que volta na lista.
type History interface {
	Read(ctx context.Context, source string, since int64, keywords []string) ([]model.Message, error)
}
