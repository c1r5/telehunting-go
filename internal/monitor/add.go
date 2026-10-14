package monitor

import (
	"errors"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
)

func newAdd(svc *Service) *cobra.Command {
	command := &cobra.Command{
		Use:           "add <link|id>",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return svc.add(args[0])
		},
	}
	return command
}

func (s *Service) add(input string) error {
	seed, err := scan.Parse(input)
	if err != nil {
		return &config.FieldError{Field: "monitor_target"}
	}
	db, err := s.database.DB()
	if err != nil {
		return err
	}
	count, err := countTargets(db, seed.Normalized)
	if err != nil {
		return err
	}
	if count > 0 {
		return errors.New("alvo já existe")
	}
	return createTarget(db, &model.MonitorTarget{
		Input:      seed.Input,
		Normalized: seed.Normalized,
		Enabled:    true,
		CreatedAt:  time.Now().Unix(),
	})
}
