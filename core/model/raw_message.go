package model

import (
	"context"
	"database/sql/driver"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

// JSON é um valor jsonb. O texto já é JSON.
type JSON []byte

// GormDataType devolve o tipo genérico da coluna.
func (JSON) GormDataType() string { return "jsonb" }

// GormDBDataType devolve jsonb no PostgreSQL.
func (JSON) GormDBDataType(*gorm.DB, *schema.Field) string { return "jsonb" }

// GormValue envia o texto com cast para jsonb.
func (j JSON) GormValue(context.Context, *gorm.DB) clause.Expr {
	if len(j) == 0 {
		return gorm.Expr("NULL")
	}
	return gorm.Expr("?::jsonb", string(j))
}

// Value devolve o JSON para o driver.
func (j JSON) Value() (driver.Value, error) {
	if j == nil {
		return nil, nil
	}
	return string(j), nil
}

// Scan lê jsonb vindo do banco.
func (j *JSON) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*j = nil
		return nil
	case []byte:
		*j = append(JSON(nil), v...)
		return nil
	case string:
		*j = JSON(v)
		return nil
	default:
		return fmt.Errorf("json: tipo %T", value)
	}
}

// RawMessage é uma linha de raw_messages.
//
// Uma linha é uma mensagem do Telegram. constructor diz se o objeto é
// message, messageService ou messageEmpty. raw guarda o JSON do objeto.
// O caminho do scan fica nas colunas seed_*, entry_* e path.
//
// A chave única é (peer_type, peer_id, message_id), com o nome
// uidx_raw_message. peer_type vazio e peer_id 0 entram na chave quando a
// mensagem não tem peer. Há índice em scan_id (idx_raw_messages_scan_id) e
// em seed_normalized (idx_raw_messages_seed_normalized).
//
// peer_type e from_type usam user, chat ou channel. media_constructor e
// action_constructor usam o nome TL do objeto, quando existe.
// has_attachment fica verdadeiro para foto, documento, vídeo, voz e os outros
// anexos. MessageMediaEmpty e MessageMediaWebPage ficam falsos. Datas são
// unix segundos. text é o campo TL message. path é um array JSON de links
// normalizados, da semente até o chat da mensagem. Na profundidade 0 esse
// array tem um elemento e entry_from fica vazio.
//
//	erDiagram
//	    raw_messages {
//	        bigint id PK
//	        text peer_type "not null"
//	        bigint peer_id "not null"
//	        int message_id "not null"
//	        text constructor "not null"
//	        bigint date
//	        bigint edit_date
//	        text from_type
//	        bigint from_id
//	        text text
//	        boolean out "not null default false"
//	        boolean mentioned "not null default false"
//	        boolean media_unread "not null default false"
//	        boolean silent "not null default false"
//	        boolean post "not null default false"
//	        boolean from_scheduled "not null default false"
//	        boolean legacy "not null default false"
//	        boolean edit_hide "not null default false"
//	        boolean pinned "not null default false"
//	        boolean noforwards "not null default false"
//	        int reply_to_message_id
//	        text fwd_from_peer_type
//	        bigint fwd_from_peer_id
//	        int fwd_from_message_id
//	        bigint fwd_date
//	        bigint via_bot_id
//	        bigint grouped_id
//	        int views
//	        int forwards
//	        text post_author
//	        text media_constructor
//	        boolean has_attachment "not null default false"
//	        text action_constructor
//	        jsonb raw "not null"
//	        text scan_id "not null"
//	        bigint scanned_at "not null"
//	        text seed_input "not null"
//	        text seed_normalized "not null"
//	        text entry_input "not null"
//	        text entry_normalized "not null"
//	        int entry_depth "not null"
//	        text entry_from
//	        jsonb path "not null"
//	        bigint entry_entity_id
//	        text entry_entity_type
//	        text entry_title
//	        text entry_username
//	    }
type RawMessage struct {
	ID uint `gorm:"primaryKey"`

	PeerType  string `gorm:"not null;uniqueIndex:uidx_raw_message,priority:1"`
	PeerID    int64  `gorm:"not null;uniqueIndex:uidx_raw_message,priority:2"`
	MessageID int32  `gorm:"not null;uniqueIndex:uidx_raw_message,priority:3"`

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

	ReplyToMessageID  *int32
	FwdFromPeerType   *string
	FwdFromPeerID     *int64
	FwdFromMessageID  *int32
	FwdDate           *int64
	ViaBotID          *int64
	GroupedID         *int64
	Views             *int32
	Forwards          *int32
	PostAuthor        *string
	MediaConstructor  *string
	HasAttachment     bool `gorm:"not null;default:false"`
	ActionConstructor *string

	Raw JSON `gorm:"type:jsonb;not null"`

	ScanID          string `gorm:"not null;index:idx_raw_messages_scan_id"`
	ScannedAt       int64  `gorm:"not null"`
	SeedInput       string `gorm:"not null"`
	SeedNormalized  string `gorm:"not null;index:idx_raw_messages_seed_normalized"`
	EntryInput      string `gorm:"not null"`
	EntryNormalized string `gorm:"not null"`
	EntryDepth      int32  `gorm:"not null"`
	EntryFrom       string
	Path            JSON `gorm:"type:jsonb;not null"`
	EntryEntityID   *int64
	EntryEntityType *string
	EntryTitle      *string
	EntryUsername   *string
}

// TableName devolve o nome da tabela.
func (RawMessage) TableName() string { return "raw_messages" }
