package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

func newMonitor(stdout io.Writer, sessionPath *string, setup func(int, string, *telegram.Options)) *cobra.Command {
	command := &cobra.Command{
		Use:           "monitor",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			fmt.Fprint(command.ErrOrStderr(), usageText)
			return nil
		},
	}
	command.AddCommand(newMonitorAdd())
	command.AddCommand(newMonitorStatus())
	command.AddCommand(newMonitorRun(stdout, sessionPath, setup))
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

func newMonitorStatus() *cobra.Command {
	return &cobra.Command{
		Use:           "status",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			db, err := openDB()
			if err != nil {
				return err
			}
			defer db.Close()
			var row model.MonitorState
			err = db.Gorm().First(&row, 1).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return &config.FieldError{Field: "monitor_state"}
			}
			if err != nil {
				return &runError{err: err}
			}
			_, err = io.WriteString(command.OutOrStdout(), formatMonitorStatus(row))
			if err != nil {
				return &runError{err: err}
			}
			return nil
		},
	}
}

func formatMonitorStatus(row model.MonitorState) string {
	return field("status", row.Status) +
		field("round", fmt.Sprintf("%d", row.Round)) +
		field("started", formatUnix(row.LastStartedAt)) +
		field("finished", formatUnix(row.LastFinishedAt)) +
		field("targets", fmt.Sprintf("%d", row.TargetsTotal)) +
		field("done", fmt.Sprintf("%d", row.TargetsDone)) +
		field("batch", fmt.Sprintf("%d", row.CurrentBatch)) +
		field("error", row.LastError)
}

func field(name, value string) string {
	if value == "" {
		return name + ":\n"
	}
	return name + ": " + value + "\n"
}

func formatUnix(sec *int64) string {
	if sec == nil {
		return ""
	}
	return time.Unix(*sec, 0).UTC().Format(time.RFC3339)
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
