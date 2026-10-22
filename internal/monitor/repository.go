package monitor

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errTargetExists = errors.New("alvo já existe")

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
	result := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "normalized"}},
		DoNothing: true,
	}).Create(row)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errTargetExists
	}
	if row.SeedTargetID == 0 {
		row.SeedTargetID = row.ID
		return db.Model(row).Update("seed_target_id", row.ID).Error
	}
	return nil
}

type queueCounts struct {
	active  int64
	queued  int64
	invalid int64
}

func countQueues(db *gorm.DB, status string) (queueCounts, error) {
	var counts queueCounts
	if err := db.Model(&model.MonitorTarget{}).Where("state = ?", "queued").Count(&counts.queued).Error; err != nil {
		return counts, err
	}
	if err := db.Model(&model.MonitorTarget{}).Where("state = ?", "invalid").Count(&counts.invalid).Error; err != nil {
		return counts, err
	}
	if status != "running" {
		return counts, nil
	}
	err := db.Model(&model.MonitorTarget{}).Where("state = ?", "processing").Count(&counts.active).Error
	return counts, err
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
	return updateMonitor(db, now, map[string]any{
		"status":         "idle",
		"workers_active": int32(0),
		"phase":          "",
		"wait_until":     nil,
	})
}

func beginRound(db *gorm.DB, round int32, batch int32, now time.Time) error {
	startedAt := now.Unix()
	return updateMonitor(db, now, map[string]any{
		"round":            round,
		"last_started_at":  startedAt,
		"last_finished_at": nil,
		"last_error":       "",
		"current_batch":    batch,
		"targets_total":    batch,
		"targets_done":     0,
		"workers_active":   int32(0),
		"targets_error":    int32(0),
		"targets_found":    int32(0),
		"phase":            "scanning",
		"wait_until":       nil,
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

// eligible limita a passada aos alvos online e aos que ainda não têm presence.
// Offline e invalid ficam de fora. Enabled false também.
func eligible(db *gorm.DB) *gorm.DB {
	return db.Where("enabled = ? AND (presence = ? OR (presence = ? AND state <> ?))", true, "online", "", "invalid")
}

func nextBatch(db *gorm.DB, afterID uint, limit int) ([]model.MonitorTarget, error) {
	if limit < 1 {
		return nil, nil
	}
	var rows []model.MonitorTarget
	err := eligible(db).Where("id > ?", afterID).Order("id").Limit(limit).Find(&rows).Error
	return rows, err
}

func moreAfter(db *gorm.DB, afterID uint) (bool, error) {
	var count int64
	err := eligible(db.Model(&model.MonitorTarget{})).Where("id > ?", afterID).Count(&count).Error
	return count > 0, err
}

func startPass(db *gorm.DB, now time.Time) error {
	var count int64
	if err := eligible(db.Model(&model.MonitorTarget{})).Count(&count).Error; err != nil {
		return err
	}
	return updateMonitor(db, now, map[string]any{
		"list_after_id":   uint(0),
		"pass_started_at": now.Unix(),
		"pass_targets":    int32(count),
		"pass_batches":    int32(0),
		"pass_complete":   false,
	})
}

func finishPass(db *gorm.DB, now time.Time) error {
	return updateMonitor(db, now, map[string]any{
		"pass_complete": true,
	})
}

func settleTarget(db *gorm.DB, id uint, scanErr error) error {
	var current model.MonitorTarget
	if err := db.First(&current, id).Error; err != nil {
		return err
	}
	if current.State != "processing" {
		return nil
	}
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

func applyResolution(db *gorm.DB, id uint, entry scan.Entry, now time.Time) error {
	title, description, link, visibility := "", "", "", ""
	var peer *int64
	if entry.Entity != nil {
		title = entry.Entity.Title
		description = entry.Entity.Description
		if entry.Entity.Username != "" {
			link = "https://t.me/" + entry.Entity.Username
			visibility = "public"
		} else if entry.Entity.ID != 0 {
			visibility = "private"
		}
		if entry.Entity.ID != 0 {
			value := entry.Entity.ID
			peer = &value
		}
	}
	if link == "" && strings.Contains(entry.Input, "/joinchat/") {
		link = entry.Input
	}
	presence, state := classifyResolution(entry)
	updates := map[string]any{
		"presence":    presence,
		"state":       state,
		"title":       title,
		"description": description,
		"link":        link,
		"visibility":  visibility,
		"peer_id":     peer,
		"checked_at":  now.Unix(),
	}
	result := db.Model(&model.MonitorTarget{}).Where("id = ?", id).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &config.FieldError{Field: "monitor_target"}
	}
	return nil
}

func recordActivity(db *gorm.DB, row model.MonitorTarget, messages, links int, lookback int64, now time.Time, scanErr error) error {
	state := "done"
	last := ""
	if scanErr != nil {
		state = "error"
		last = scanErr.Error()
	}
	fields := []string{"messages_read", "links_found", "messages_24h", "scraped_at", "last_error", "state"}
	updates := map[string]any{
		"messages_read": int32(messages),
		"links_found":   int32(links),
		"messages_24h":  int32(0),
		"scraped_at":    now.Unix(),
		"last_error":    last,
		"state":         state,
	}
	if row.PeerID != nil {
		var count int64
		if err := db.Model(&model.RawMessage{}).Where("peer_id = ? AND date >= ?", *row.PeerID, now.Unix()-86400).Count(&count).Error; err != nil {
			return err
		}
		updates["messages_24h"] = int32(count)
		var latest sql.NullInt64
		err := db.Raw(`SELECT MAX(date) FROM raw_messages WHERE peer_id = ? AND date >= ?`, *row.PeerID, now.Unix()-lookback).Row().Scan(&latest)
		if err != nil {
			return err
		}
		if latest.Valid {
			updates["last_message_at"] = latest.Int64
			fields = append(fields, "last_message_at")
		}
	}
	result := db.Model(&model.MonitorTarget{}).Where("id = ?", row.ID).Select(fields).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &config.FieldError{Field: "monitor_target"}
	}
	return nil
}

func enqueueLink(db *gorm.DB, parent model.MonitorTarget, link scan.Link, now time.Time) error {
	raw := link.URL
	if raw == "" {
		raw = link.Normalized
	}
	seed, err := scan.Parse(raw)
	if err != nil || seed.Normalized == "" || seed.Normalized == parent.Normalized {
		return nil
	}
	var count int64
	if err := db.Model(&model.MonitorTarget{}).Where("normalized = ?", seed.Normalized).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	from := parent.ID
	if err := createTarget(db, &model.MonitorTarget{
		Input:        seed.Input,
		Normalized:   seed.Normalized,
		Enabled:      true,
		CreatedAt:    now.Unix(),
		State:        "queued",
		FromTargetID: &from,
		SeedTargetID: parent.SeedTargetID,
	}); err != nil {
		if errors.Is(err, errTargetExists) {
			return nil
		}
		return err
	}
	return updateMonitor(db, now, map[string]any{
		"targets_found": gorm.Expr("targets_found + ?", 1),
	})
}

func classifyResolution(entry scan.Entry) (string, string) {
	switch entry.Error {
	case "resolução falhou", "semente inválida", "usuário", "tipo desconhecido":
		return "", "invalid"
	case "":
		if entry.Entity != nil && (entry.Entity.Type == "channel" || entry.Entity.Type == "chat") {
			return "online", "processing"
		}
		return "", "invalid"
	default:
		return "offline", "queued"
	}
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
