package model

import "gorm.io/datatypes"

// RawMessage é uma linha de raw_messages.
// A chave única é peer_type, peer_id e message_id.
type RawMessage struct {
	ID uint `gorm:"primaryKey"`

	PeerType  string `gorm:"not null;uniqueIndex:uidx_raw_message,priority:1"`
	PeerID    int64  `gorm:"not null;uniqueIndex:uidx_raw_message,priority:2"`
	MessageID int    `gorm:"not null;uniqueIndex:uidx_raw_message,priority:3"`

	Constructor string `gorm:"not null"`

	Date     *int64
	EditDate *int64
	FromType *string
	FromID   *int64
	Text     *string

	Out           bool `gorm:"not null;default:false"`
	Mentioned     bool `gorm:"not null;default:false"`
	MediaUnread   bool `gorm:"not null;default:false"`
	Silent        bool `gorm:"not null;default:false"`
	Post          bool `gorm:"not null;default:false"`
	FromScheduled bool `gorm:"not null;default:false"`
	Legacy        bool `gorm:"not null;default:false"`
	EditHide      bool `gorm:"not null;default:false"`
	Pinned        bool `gorm:"not null;default:false"`
	Noforwards    bool `gorm:"not null;default:false"`

	ReplyToMessageID  *int
	FwdFromPeerType   *string
	FwdFromPeerID     *int64
	FwdFromMessageID  *int
	FwdDate           *int64
	ViaBotID          *int64
	GroupedID         *int64
	Views             *int
	Forwards          *int
	PostAuthor        *string
	MediaConstructor  *string
	ActionConstructor *string

	Raw datatypes.JSON `gorm:"type:jsonb;not null"`

	ScanID          string `gorm:"not null;index:idx_raw_messages_scan_id"`
	ScannedAt       int64  `gorm:"not null"`
	SeedInput       string `gorm:"not null"`
	SeedNormalized  string `gorm:"not null;index:idx_raw_messages_seed_normalized"`
	EntryInput      string `gorm:"not null"`
	EntryNormalized string `gorm:"not null"`
	EntryDepth      int    `gorm:"not null"`
	EntryFrom       string
	Path            datatypes.JSON `gorm:"type:jsonb;not null"`
	EntryEntityID   *int64
	EntryEntityType *string
	EntryTitle      *string
	EntryUsername   *string
}

// TableName devolve o nome da tabela.
func (RawMessage) TableName() string { return "raw_messages" }
