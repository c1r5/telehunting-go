package monitor

import (
	"fmt"
	"io"
	"time"

	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/spf13/cobra"
)

func newStatus(svc *Service) *cobra.Command {
	return &cobra.Command{
		Use:           "status",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			db, err := svc.database.DB()
			if err != nil {
				return err
			}
			row, err := readState(db)
			if err != nil {
				return err
			}
			counts, err := countQueues(db, row.Status)
			if err != nil {
				return err
			}
			_, err = io.WriteString(command.OutOrStdout(), formatStatus(row, counts))
			return err
		},
	}
}

func formatStatus(row model.MonitorState, counts queueCounts) string {
	return field("status", row.Status) +
		field("round", fmt.Sprintf("%d", row.Round)) +
		field("started", formatUnix(row.LastStartedAt)) +
		field("finished", formatUnix(row.LastFinishedAt)) +
		field("targets", fmt.Sprintf("%d", row.TargetsTotal)) +
		field("done", fmt.Sprintf("%d", row.TargetsDone)) +
		field("batch", fmt.Sprintf("%d", row.CurrentBatch)) +
		field("error", row.LastError) +
		field("active", fmt.Sprintf("%d", counts.active)) +
		field("queued", fmt.Sprintf("%d", counts.queued)) +
		field("invalid", fmt.Sprintf("%d", counts.invalid)) +
		field("workers", fmt.Sprintf("%d", row.WorkersActive)) +
		field("errors", fmt.Sprintf("%d", row.TargetsError)) +
		field("found", fmt.Sprintf("%d", row.TargetsFound)) +
		field("phase", row.Phase) +
		field("next", formatUnix(row.WaitUntil))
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
