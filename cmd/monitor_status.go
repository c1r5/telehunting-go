package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

func newMonitorStatus(verbose *bool) *cobra.Command {
	return &cobra.Command{
		Use:           "status",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			db, err := database.NewProvider(log.New(os.Stderr, log.WithVerbose(*verbose))).DB()
			if err != nil {
				return &runError{err: err}
			}
			var row model.MonitorState
			err = db.First(&row, 1).Error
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
