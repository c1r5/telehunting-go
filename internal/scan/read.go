package scan

import (
	"context"

	"github.com/gotd/td/tg"
	"github.com/nxxhx/telehunting-go/core"
)

func readHistory(context.Context, *core.Core, *tg.Client, tg.InputPeerClass) (int, []SourceText) {
	return 0, nil
}
