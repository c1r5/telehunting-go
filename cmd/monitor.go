package cmd

import (
	"errors"
	"os"
	"strings"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
)

func newMonitor() *cobra.Command {
	command := &cobra.Command{
		Use:           "monitor",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          func(*cobra.Command, []string) error { return errUsage },
	}
	command.AddCommand(newMonitorAdd())
	return command
}

func newMonitorAdd() *cobra.Command {
	command := &cobra.Command{
		Use:           "add <link|id>",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			seed, err := scan.Parse(args[0])
			if err != nil {
				return &config.FieldError{Field: "monitor_target"}
			}
			db, err := openDB()
			if err != nil {
				return err
			}
			defer db.Close()
			var count int64
			if err := db.Gorm().Model(&model.MonitorTarget{}).Where("normalized = ?", seed.Normalized).Count(&count).Error; err != nil {
				return &runError{err: err}
			}
			if count > 0 {
				return &runError{err: errors.New("alvo já existe")}
			}
			row := model.MonitorTarget{
				Input:      seed.Input,
				Normalized: seed.Normalized,
				Enabled:    true,
				CreatedAt:  time.Now().Unix(),
			}
			if err := db.Gorm().Create(&row).Error; err != nil {
				return &runError{err: err}
			}
			return nil
		},
	}
	return command
}

func openDB() (*database.DB, error) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		return nil, &config.FieldError{Field: "database_url"}
	}
	db, err := database.Open(dsn)
	if err != nil {
		return nil, &runError{err: err}
	}
	return db, nil
}
