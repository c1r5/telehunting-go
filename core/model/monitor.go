package model

// MonitorConfig é a linha única de monitor_config.
// id fica 1. keywords é um array JSON de strings. Lista vazia é [].
// workers é o limite de workers do monitor run. O padrão é 4.
type MonitorConfig struct {
	ID              int   `gorm:"primaryKey"`
	IntervalSeconds int64 `gorm:"not null"`
	BatchSize       int32 `gorm:"not null"`
	DelayMinSeconds int32 `gorm:"not null"`
	DelayMaxSeconds int32 `gorm:"not null"`
	LookbackSeconds int64 `gorm:"not null"`
	Keywords        JSON  `gorm:"type:jsonb;not null"`
	Workers         int32 `gorm:"not null;default:4"`
}

// TableName devolve o nome da tabela.
func (MonitorConfig) TableName() string { return "monitor_config" }

// MonitorState é a linha única de monitor_state.
// id fica 1. status é idle ou running. Datas nulas ainda não ocorreram.
// workers_active é quantos workers estão numa visita.
// targets_error conta visitas da rodada que terminaram com erro.
// targets_found conta alvos inseridos na rodada a partir de um link.
// phase é scanning ou waiting, e fica vazia com o monitor solto.
// wait_until é o unix UTC em que a espera entre rodadas acaba.
// current_batch é quantos alvos a rodada pegou.
// list_after_id é o último id já pego nesta passada. O próximo batch começa depois dele.
// pass_started_at é o início da passada. pass_targets é a contagem, nesse início, dos alvos
// enabled com presence online, ou sem presence e fora de invalid.
// pass_batches é quantos batches já foram pegos. pass_complete segura a passada até interval_seconds.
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
	WorkersActive  int32  `gorm:"not null;default:0"`
	TargetsError   int32  `gorm:"not null;default:0"`
	TargetsFound   int32  `gorm:"not null;default:0"`
	Phase          string `gorm:"not null;default:''"`
	WaitUntil      *int64
	ListAfterID    uint `gorm:"not null;default:0"`
	PassStartedAt  *int64
	PassTargets    int32 `gorm:"not null;default:0"`
	PassBatches    int32 `gorm:"not null;default:0"`
	PassComplete   bool  `gorm:"not null;default:false"`
}

// TableName devolve o nome da tabela.
func (MonitorState) TableName() string { return "monitor_state" }

// MonitorTarget é um alvo de monitor_targets.
// normalized é único. keywords e lookback_seconds nulos usam monitor_config.
// state começa em queued. seed_target_id é a raiz da árvore.
// No alvo incluído por monitor add, seed_target_id é o próprio id.
// from_target_id é o alvo em que o link apareceu. Na raiz fica nulo.
// title, description, link e visibility ficam vazios quando não houver valor.
// peer_id, last_message_at, checked_at e scraped_at ficam nulos nesse caso.
// messages_24h conta mensagens do peer com data nas últimas 24 horas já gravadas.
type MonitorTarget struct {
	ID              uint   `gorm:"primaryKey"`
	Input           string `gorm:"not null"`
	Normalized      string `gorm:"not null;uniqueIndex:uidx_monitor_target_normalized"`
	Enabled         bool   `gorm:"not null;default:true"`
	Keywords        JSON   `gorm:"type:jsonb"`
	LookbackSeconds *int64
	CreatedAt       int64  `gorm:"not null"`
	State           string `gorm:"not null;default:queued"`
	Presence        string `gorm:"not null;default:''"`
	Title           string `gorm:"not null;default:''"`
	Description     string `gorm:"not null;default:''"`
	Link            string `gorm:"not null;default:''"`
	PeerID          *int64
	Visibility      string `gorm:"not null;default:''"`
	MessagesRead    int32  `gorm:"not null;default:0"`
	LinksFound      int32  `gorm:"not null;default:0"`
	Messages24h     int32  `gorm:"column:messages_24h;not null;default:0"`
	LastMessageAt   *int64
	LastError       string `gorm:"not null;default:''"`
	CheckedAt       *int64
	ScrapedAt       *int64
	SeedTargetID    uint `gorm:"not null;default:0"`
	FromTargetID    *uint
}

// TableName devolve o nome da tabela.
func (MonitorTarget) TableName() string { return "monitor_targets" }
