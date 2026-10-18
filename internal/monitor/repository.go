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

func beginRound(db *gorm.DB, round int32, targets int32, workers int32, now time.Time) error {
	startedAt := now.Unix()
	return updateMonitor(db, now, map[string]any{
		"round":            round,
		"last_started_at":  startedAt,
		"last_finished_at": nil,
		"last_error":       "",
		"current_batch":    workers,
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

func requeueTargets(db *gorm.DB) (int32, error) {
	err := db.Model(&model.MonitorTarget{}).
		Where("enabled = ? AND state IN ?", true, []string{"queued", "done", "error", "processing"}).
		Update("state", "queued").Error
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&model.MonitorTarget{}).Where("enabled = ? AND state = ?", true, "queued").Count(&count).Error
	return int32(count), err
}

func queuedTargets(db *gorm.DB) (int64, error) {
	var count int64
	err := db.Model(&model.MonitorTarget{}).Where("enabled = ? AND state = ?", true, "queued").Count(&count).Error
	return count, err
}

func claimTarget(db *gorm.DB, lookback int64, keywords []string) (targetSettings, bool, error) {
	var row model.MonitorTarget
	err := db.Transaction(func(tx *gorm.DB) error {
		var claimed []model.MonitorTarget
		err := tx.Raw(`UPDATE monitor_targets SET state = 'processing'
			WHERE id = (
				SELECT id FROM monitor_targets
				WHERE enabled = true AND state = 'queued'
				ORDER BY id
				FOR UPDATE SKIP LOCKED
				LIMIT 1
			)
			RETURNING *`).Scan(&claimed).Error
		if err != nil {
			return err
		}
		if len(claimed) == 0 {
			return nil
		}
		row = claimed[0]
		return nil
	})
	if err != nil || row.ID == 0 {
		return targetSettings{}, false, err
	}
	target, err := targetFrom(row, lookback, keywords)
	if err != nil {
		return targetSettings{}, false, err
	}
	return target, true, nil
}

func settleTarget(db *gorm.DB, id uint, scanErr error) error {
	state := "done"
	if scanErr != nil {
		state = "error"
	}
	result := db.Model(&model.MonitorTarget{}).Where("id = ?", id).Update("state", state)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &config.FieldError{Field: "monitor_target"}
	}
	return nil
}

func targetFrom(row model.MonitorTarget, lookback int64, keywords []string) (targetSettings, error) {
	target := targetSettings{row: row, lookbackSeconds: lookback, keywords: append([]string{}, keywords...)}
	if row.LookbackSeconds != nil {
		if *row.LookbackSeconds < 1 {
			return targetSettings{}, &config.FieldError{Field: "lookback_seconds"}
		}
		target.lookbackSeconds = *row.LookbackSeconds
	}
	if row.Keywords != nil {
		var targetKeywords []string
		if err := json.Unmarshal(row.Keywords, &targetKeywords); err != nil || targetKeywords == nil {
			return targetSettings{}, &config.FieldError{Field: "keywords"}
		}
		target.keywords = targetKeywords
	}
	return target, nil
}
