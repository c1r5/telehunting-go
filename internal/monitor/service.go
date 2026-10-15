package monitor

import (
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/nxxhx/telehunting-go/pkgs/log"
	"github.com/nxxhx/telehunting-go/pkgs/module"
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
