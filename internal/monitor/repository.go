package monitor

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type targetSettings struct {
	row             model.MonitorTarget
	lookbackSeconds int64
	keywords        []string
}

func countTargets(db *gorm.DB, normalized string) (int64, error) {
	var count int64
	err := db.Model(&model.MonitorTarget{}).Where("normalized = ?", normalized).Count(&count).Error
	return count, err
}

func createTarget(db *gorm.DB, row *model.MonitorTarget) error {
	if row.State == "" {
		row.State = "queued"
	}
	if err := db.Create(row).Error; err != nil {
		return err
	}
	if row.SeedTargetID == 0 {
		row.SeedTargetID = row.ID
		return db.Model(row).Update("seed_target_id", row.ID).Error
	}
	return nil
}

func readState(db *gorm.DB) (model.MonitorState, error) {
	var row model.MonitorState
	err := db.First(&row, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, &config.FieldError{Field: "monitor_state"}
	}
	return row, err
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

func beginRound(db *gorm.DB, round int32, targets int32, now time.Time) error {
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

func markInterrupted(db *gorm.DB, now time.Time) error {
	return updateMonitor(db, now, map[string]any{
		"last_error":       errInterrupted.Error(),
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

func loadTargets(db *gorm.DB, lookback int64, keywords []string) ([]targetSettings, error) {
	var rows []model.MonitorTarget
	if err := db.Where("enabled = ?", true).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	targets := make([]targetSettings, 0, len(rows))
	for _, row := range rows {
		target := targetSettings{row: row, lookbackSeconds: lookback, keywords: append([]string{}, keywords...)}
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
