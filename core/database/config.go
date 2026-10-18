package database

import (
	"encoding/json"
	"errors"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/model"
	"gorm.io/gorm"
)

// ReadMonitorConfig lê a linha 1 e devolve as palavras-chave já conferidas.
// Linha ausente ou valor inválido devolve o nome do campo.
func ReadMonitorConfig(db *gorm.DB) (model.MonitorConfig, []string, error) {
	var row model.MonitorConfig
	err := db.First(&row, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, nil, &config.FieldError{Field: "monitor_config"}
	}
	if err != nil {
		return row, nil, err
	}
	if row.IntervalSeconds < 1 {
		return row, nil, &config.FieldError{Field: "interval_seconds"}
	}
	if row.BatchSize < 1 {
		return row, nil, &config.FieldError{Field: "batch_size"}
	}
	if row.DelayMinSeconds < 1 {
		return row, nil, &config.FieldError{Field: "delay_min_seconds"}
	}
	if row.DelayMaxSeconds < row.DelayMinSeconds || row.DelayMaxSeconds > 3600 {
		return row, nil, &config.FieldError{Field: "delay_max_seconds"}
	}
	if row.LookbackSeconds < 1 {
		return row, nil, &config.FieldError{Field: "lookback_seconds"}
	}
	if row.Workers < 1 {
		return row, nil, &config.FieldError{Field: "workers"}
	}
	var words []string
	if err := json.Unmarshal(row.Keywords, &words); err != nil || words == nil {
		return row, nil, &config.FieldError{Field: "keywords"}
	}
	return row, words, nil
}
