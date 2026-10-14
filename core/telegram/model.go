package telegram

import (
	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

// Setup recebe o app lido do bolt antes de conectar. O teste aponta o resolver para o cluster.
type Setup = func(appID int, appHash string, opts *gotd.Options)

// PeerKind é o tipo de um chat. Either só vale na busca por id.
type PeerKind string

const (
	PeerChannel PeerKind = "channel"
	PeerChat    PeerKind = "chat"
	PeerUser    PeerKind = "user"
	PeerEither  PeerKind = "either"
)

// ChatInfo é o metadado público de um chat, com o access_hash guardado para join e histórico.
type ChatInfo struct {
	ID          int64
	Type        PeerKind
	Title       string
	Username    string
	Display     string
	Description string

	accessHash int64
	label      string
}

// Account é a conta da sessão.
type Account struct {
	ID        int64
	Username  string
	FirstName string
	LastName  string
	Phone     string
	Bot       bool
}

// Link é um alvo por username ou por convite. Hash preenchido é joinchat.
// Input é o texto original, usado nas linhas de log do join.
type Link struct {
	Input    string
	Username string
	Hash     string
}

// Cursor é o offset_id da próxima página do histórico. Zero começa da mensagem mais nova.
type Cursor struct {
	OffsetID int
}

// HistoryPage é uma página de messages.getHistory, da mais nova para a mais antiga.
// Last marca a página depois da qual não há o que pedir.
type HistoryPage struct {
	Offset   int
	Messages []Message
	Next     Cursor
	Last     bool
}

// Message é uma mensagem do histórico. Constructor vazio é um tipo que o gotd não descreve.
type Message struct {
	ID               int
	Date             int
	HasDate          bool
	Text             string
	Constructor      string
	MediaConstructor string
	HasAttachment    bool
	PeerType         string
	PeerID           int64
	Raw              []byte
}

func (c ChatInfo) peer() tg.InputPeerClass {
	switch c.Type {
	case PeerChannel:
		return &tg.InputPeerChannel{ChannelID: c.ID, AccessHash: c.accessHash}
	case PeerChat:
		return &tg.InputPeerChat{ChatID: c.ID}
	case PeerUser:
		return &tg.InputPeerUser{UserID: c.ID, AccessHash: c.accessHash}
	default:
		return &tg.InputPeerEmpty{}
	}
}
