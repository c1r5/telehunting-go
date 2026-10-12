package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/signal"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errMonitorInterrupted = errors.New("interrompido")

var (
	monitorContext = func() (context.Context, context.CancelFunc) {
		return signal.NotifyContext(context.Background(), os.Interrupt)
	}
	monitorClock = time.Now
	monitorPause = waitMonitor
	monitorGap   = randomMonitorDelay
	monitorVisit = scanMonitorTarget
)

type monitorTargetSettings struct {
	row             model.MonitorTarget
	lookbackSeconds int64
	keywords        []string
}

type monitorScanCall struct {
	ScanID          string
	LookbackSeconds int64
	Keywords        []string
}

type monitorRuntime struct {
	now        func() time.Time
	wait       func(context.Context, time.Duration) error
	delay      func(int32, int32) time.Duration
	scanTarget func(context.Context, string, string, monitorScanCall, func(int, string, *telegram.Options), io.Writer) error
}

func newMonitorRun(stdout io.Writer, sessionPath *string, verbose *bool, setup func(int, string, *telegram.Options)) *cobra.Command {
	command := &cobra.Command{
		Use:           "run",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			ctx, stop := monitorContext()
			defer stop()
			if err := runMonitorProcess(ctx, *sessionPath, setup, stdout, *verbose); err != nil {
				return &runError{err: err}
			}
			return nil
		},
	}
	command.Flags().StringVar(sessionPath, "session", "", "caminho do bolt")
	return command
}

func runMonitorProcess(ctx context.Context, sessionPath string, setup func(int, string, *telegram.Options), stdout io.Writer, verbose bool) (retErr error) {
	db, err := openDB(verbose)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()
	return runMonitorWith(ctx, db, sessionPath, setup, stdout, monitorRuntime{
		now:   monitorClock,
		wait:  monitorPause,
		delay: monitorGap,
		scanTarget: func(ctx context.Context, input, sessionPath string, call monitorScanCall, setup func(int, string, *telegram.Options), stdout io.Writer) error {
			return monitorVisit(ctx, input, sessionPath, call, setup, stdout, verbose)
		},
	})
}

func runMonitorWith(ctx context.Context, db *database.DB, sessionPath string, setup func(int, string, *telegram.Options), stdout io.Writer, runtime monitorRuntime) (retErr error) {
	settings, globalKeywords, err := database.ReadMonitorConfig(db.Gorm())
	if err != nil {
		return err
	}
	round, err := claimMonitor(db.Gorm(), runtime.now())
	if err != nil {
		return err
	}
	defer func() {
		if err := releaseMonitor(db.Gorm(), runtime.now()); err != nil {
			retErr = errors.Join(retErr, err)
		}
	}()

	firstRound := true
	for {
		if !firstRound {
			settings, globalKeywords, err = database.ReadMonitorConfig(db.Gorm())
			if err != nil {
				return err
			}
		}
		firstRound = false
		startedAt := runtime.now()
		targets, err := loadMonitorTargets(db.Gorm(), settings.LookbackSeconds, globalKeywords)
		if err != nil {
			return err
		}
		round++
		if err := beginMonitorRound(db.Gorm(), round, int32(len(targets)), startedAt); err != nil {
			return err
		}

		done := int32(0)
		batches := 0
		for start := 0; start < len(targets); start += int(settings.BatchSize) {
			batch := targets[start:min(start+int(settings.BatchSize), len(targets))]
			batches++
			if err := updateMonitor(db.Gorm(), runtime.now(), map[string]any{"current_batch": int32(batches)}); err != nil {
				return err
			}
			for _, target := range batch {
				if ctx.Err() != nil {
					if err := markMonitorInterrupted(db.Gorm(), runtime.now()); err != nil {
						return errors.Join(errMonitorInterrupted, err)
					}
					return errMonitorInterrupted
				}
				call := monitorScanCall{
					ScanID:          fmt.Sprintf("monitor-%d", round),
					LookbackSeconds: target.lookbackSeconds,
					Keywords:        append([]string{}, target.keywords...),
				}
				scanErr := runtime.scanTarget(ctx, target.row.Input, sessionPath, call, setup, stdout)
				if ctx.Err() != nil {
					if err := markMonitorInterrupted(db.Gorm(), runtime.now()); err != nil {
						return errors.Join(errMonitorInterrupted, err)
					}
					return errMonitorInterrupted
				}
				done++
				updates := map[string]any{"targets_done": done}
				if scanErr != nil {
					updates["last_error"] = scanErr.Error()
				}
				if err := updateMonitor(db.Gorm(), runtime.now(), updates); err != nil {
					return err
				}
			}
			if start+len(batch) < len(targets) {
				delay := runtime.delay(settings.DelayMinSeconds, settings.DelayMaxSeconds)
				if err := runtime.wait(ctx, delay); err != nil {
					if ctx.Err() != nil || errors.Is(err, context.Canceled) {
						if updateErr := markMonitorInterrupted(db.Gorm(), runtime.now()); updateErr != nil {
							return errors.Join(errMonitorInterrupted, updateErr)
						}
						return errMonitorInterrupted
					}
					return err
				}
			}
		}

		finishedAt := runtime.now()
		if err := updateMonitor(db.Gorm(), finishedAt, map[string]any{
			"last_finished_at": finishedAt.Unix(),
			"targets_done":     done,
		}); err != nil {
			return err
		}
		remaining := time.Duration(settings.IntervalSeconds)*time.Second - finishedAt.Sub(startedAt)
		if remaining <= 0 {
			continue
		}
		if err := runtime.wait(ctx, remaining); err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}
	}
}

func claimMonitor(db *gorm.DB, now time.Time) (int32, error) {
	var round int32
	err := db.Transaction(func(tx *gorm.DB) error {
		var state model.MonitorState
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state, 1).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &config.FieldError{Field: "monitor_state"}
		}
		if err != nil {
			return err
		}
		if state.Status == "running" {
			return errors.New("monitor em execução")
		}
		round = state.Round
		return tx.Model(&model.MonitorState{}).Where("id = ?", 1).Updates(map[string]any{
			"status":     "running",
			"updated_at": now.Unix(),
		}).Error
	})
	return round, err
}

func releaseMonitor(db *gorm.DB, now time.Time) error {
	return updateMonitor(db, now, map[string]any{"status": "idle"})
}

func beginMonitorRound(db *gorm.DB, round int32, targets int32, now time.Time) error {
	startedAt := now.Unix()
	return updateMonitor(db, now, map[string]any{
		"round":            round,
		"last_started_at":  startedAt,
		"last_finished_at": nil,
		"last_error":       "",
		"current_batch":    0,
		"targets_total":    targets,
		"targets_done":     0,
	})
}

func markMonitorInterrupted(db *gorm.DB, now time.Time) error {
	return updateMonitor(db, now, map[string]any{
		"last_error":       errMonitorInterrupted.Error(),
		"last_finished_at": now.Unix(),
	})
}

func updateMonitor(db *gorm.DB, now time.Time, updates map[string]any) error {
	updates["updated_at"] = now.Unix()
	result := db.Model(&model.MonitorState{}).Where("id = ?", 1).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &config.FieldError{Field: "monitor_state"}
	}
	return nil
}

func loadMonitorTargets(db *gorm.DB, lookback int64, keywords []string) ([]monitorTargetSettings, error) {
	var rows []model.MonitorTarget
	if err := db.Where("enabled = ?", true).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	targets := make([]monitorTargetSettings, 0, len(rows))
	for _, row := range rows {
		target := monitorTargetSettings{row: row, lookbackSeconds: lookback, keywords: append([]string{}, keywords...)}
		if row.LookbackSeconds != nil {
			if *row.LookbackSeconds < 1 {
				return nil, &config.FieldError{Field: "lookback_seconds"}
			}
			target.lookbackSeconds = *row.LookbackSeconds
		}
		if row.Keywords != nil {
			var targetKeywords []string
			if err := json.Unmarshal(row.Keywords, &targetKeywords); err != nil || targetKeywords == nil {
				return nil, &config.FieldError{Field: "keywords"}
			}
			target.keywords = targetKeywords
		}
		targets = append(targets, target)
	}
	return targets, nil
}

func scanMonitorTarget(ctx context.Context, input, sessionPath string, call monitorScanCall, setup func(int, string, *telegram.Options), stdout io.Writer, verbose bool) error {
	cfg := &config.Config{
		Depth:           0,
		Seeds:           []string{input},
		Session:         sessionPath,
		LookbackSeconds: call.LookbackSeconds,
		Messages:        config.Messages{Keywords: append([]string{}, call.Keywords...)},
	}
	var terminal bool
	var targetErr error
	for event := range scan.Run(&scan.Options{
		Context: ctx,
		Config:  cfg,
		Log:     stdout,
		Verbose: verbose,
		Setup:   setup,
		ID:      call.ScanID,
		NoState: true,
	}) {
		switch event.Kind {
		case scan.EntryEvent:
			if event.Entry.Error != "" {
				targetErr = errors.New(event.Entry.Error)
			}
		case scan.LinkEvent:
		case scan.DoneEvent:
			terminal = true
			if event.Canceled {
				targetErr = context.Canceled
			}
		case scan.ErrorEvent:
			terminal = true
			if event.Err == nil {
				targetErr = errors.New("erro de scan sem causa")
			} else {
				targetErr = event.Err
			}
		default:
			return fmt.Errorf("tipo de evento de scan inválido: %q", event.Kind)
		}
	}
	if !terminal {
		return errors.New("stream de scan terminou sem evento terminal")
	}
	return targetErr
}

func waitMonitor(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return nil
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func randomMonitorDelay(minimum, maximum int32) time.Duration {
	seconds := int64(minimum) + rand.Int64N(int64(maximum-minimum)+1)
	return time.Duration(seconds) * time.Second
}
