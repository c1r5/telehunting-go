package monitor

import (
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/module"
	"github.com/nxxhx/telehunting-go/internal/scan"
)

type Service struct {
	client   *telegram.TelegramClient
	database *database.Provider
	logger   log.Logger
	scanner  *scan.Service
}

func newService(opts module.ModuleOptions, scanner *scan.Service) *Service {
	return &Service{client: opts.Client, database: opts.Database, logger: opts.Logger, scanner: scanner}
}
