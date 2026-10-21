package monitor

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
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
	if err := db.Create(row).Error; err != nil {
		if duplicatedTarget(err) {
			return errTargetExists
		}
		return err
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

func claimTarget(db *gorm.DB, lookback int64, keywords []string, skip []uint) (targetSettings, bool, error) {
	var row model.MonitorTarget
	err := db.Transaction(func(tx *gorm.DB) error {
		query := `UPDATE monitor_targets SET state = 'processing'
			WHERE id = (
				SELECT id FROM monitor_targets
				WHERE enabled = true AND state = 'queued'`
		args := make([]any, 0, len(skip))
		if len(skip) > 0 {
			marks := make([]string, len(skip))
			for i, id := range skip {
				marks[i] = "?"
				args = append(args, id)
			}
			query += ` AND id NOT IN (` + strings.Join(marks, ",") + `)`
		}
		query += `
				ORDER BY id
				FOR UPDATE SKIP LOCKED
				LIMIT 1
			)
			RETURNING *`
		var claimed []model.MonitorTarget
		err := tx.Raw(query, args...).Scan(&claimed).Error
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

func duplicatedTarget(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "uidx_monitor_target_normalized"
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
