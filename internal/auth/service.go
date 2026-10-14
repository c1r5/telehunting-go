package auth

import (
	"context"

	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/module"
)

type service struct {
	telegram *telegram.Service
	logger   log.Logger
}

func newService(opts module.ModuleOptions) *service {
	return &service{telegram: opts.Telegram, logger: opts.Logger}
}

func (s *service) account(ctx context.Context) (account, error) {
	self, err := s.telegram.Self(ctx)
	if err != nil {
		return account{}, err
	}
	return account{
		ID:        self.ID,
		Username:  self.Username,
		FirstName: self.FirstName,
		LastName:  self.LastName,
		Phone:     self.Phone,
		Bot:       self.Bot,
	}, nil
}
