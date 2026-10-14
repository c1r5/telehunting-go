package scan

import (
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/module"
)

// Service roda o scan sobre o cliente, o Service do Telegram e o banco do módulo.
type Service struct {
	client   *telegram.TelegramClient
	telegram *telegram.Service
	database *database.Provider
	logger   log.Logger
}

func newService(opts module.ModuleOptions) *Service {
	return &Service{client: opts.Client, telegram: opts.Telegram, database: opts.Database, logger: opts.Logger}
}

// window copia para cfg a janela e as palavras-chave do monitor_config.
func (s *Service) window(cfg *config.Config) error {
	db, err := s.database.DB()
	if err != nil {
		return err
	}
	row, words, err := database.ReadMonitorConfig(db)
	if err != nil {
		return err
	}
	cfg.LookbackSeconds = row.LookbackSeconds
	cfg.Messages.Keywords = append([]string(nil), words...)
	return nil
}
