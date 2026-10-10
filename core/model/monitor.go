package model

// MonitorConfig é a linha única de monitor_config.
// id fica 1. keywords é um array JSON de strings. Lista vazia é [].
type MonitorConfig struct {
	ID              int   `gorm:"primaryKey"`
	IntervalSeconds int64 `gorm:"not null"`
	BatchSize       int32 `gorm:"not null"`
	DelayMinSeconds int32 `gorm:"not null"`
	DelayMaxSeconds int32 `gorm:"not null"`
	LookbackSeconds int64 `gorm:"not null"`
	Keywords        JSON  `gorm:"type:jsonb;not null"`
}

// TableName devolve o nome da tabela.
func (MonitorConfig) TableName() string { return "monitor_config" }

// MonitorState é a linha única de monitor_state.
// id fica 1. status é idle ou running. Datas nulas ainda não ocorreram.
type MonitorState struct {
	ID             int    `gorm:"primaryKey"`
	Status         string `gorm:"not null"`
	Round          int32  `gorm:"not null"`
	LastStartedAt  *int64
	LastFinishedAt *int64
	LastError      string `gorm:"not null;default:''"`
	CurrentBatch   int32  `gorm:"not null"`
	TargetsTotal   int32  `gorm:"not null"`
	TargetsDone    int32  `gorm:"not null"`
	UpdatedAt      int64  `gorm:"not null"`
}

// TableName devolve o nome da tabela.
func (MonitorState) TableName() string { return "monitor_state" }

// MonitorTarget é um alvo de monitor_targets.
// normalized é único. keywords e lookback_seconds nulos usam monitor_config.
type MonitorTarget struct {
	ID              uint   `gorm:"primaryKey"`
	Input           string `gorm:"not null"`
	Normalized      string `gorm:"not null;uniqueIndex:uidx_monitor_target_normalized"`
	Enabled         bool   `gorm:"not null;default:true"`
	Keywords        JSON   `gorm:"type:jsonb"`
	LookbackSeconds *int64
	CreatedAt       int64 `gorm:"not null"`
}

// TableName devolve o nome da tabela.
func (MonitorTarget) TableName() string { return "monitor_targets" }
