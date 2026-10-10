package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/nxxhx/telehunting-go/core/contracts"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/internal/app"
)

const messageGap = 100 * time.Millisecond

// BeforeHistory runs before messages.getHistory. The network test blocks one chat here.
var BeforeHistory func(channelID int64)

var _ contracts.History = telegramHistory{}

type telegramHistory struct {
	app    *app.Core
	api    *tg.Client
	peer   tg.InputPeerClass
	since  int64
	scanID string
	entry  model.RawMessage
}

func readHistory(ctx context.Context, app *app.Core, api *tg.Client, peer tg.InputPeerClass, display string, since int64, entry model.RawMessage, start cursor, onPage func(cursor)) (int, []SourceText, bool) {
	var keywords []string
	if app != nil {
		keywords = app.Config.Messages.Keywords
	}
	h := telegramHistory{app: app, api: api, peer: peer, since: since, scanID: entry.ScanID, entry: entry}
	_, texts, n, done := h.pull(ctx, display, keywords, start, onPage)
	return n, texts, done
}

func (h telegramHistory) Read(ctx context.Context, source string, since int64, keywords []string) ([]model.Message, error) {
	h.since = since
	raws, _, _, _ := h.pull(ctx, source, keywords, cursor{}, nil)
	return raws, nil
}

func (h telegramHistory) pull(ctx context.Context, source string, keywords []string, start cursor, onPage func(cursor)) ([]model.Message, []SourceText, int, bool) {
	if h.peer == nil || h.app == nil {
		return nil, nil, 0, true
	}
	if BeforeHistory != nil {
		BeforeHistory(historyChannel(h.peer))
	}
	texts := append([]SourceText(nil), start.Texts...)
	n := start.Accepted
	offsetID := start.OffsetID
	var raws []model.Message
	if ctx.Err() != nil {
		return raws, texts, n, false
	}
	if source != "" {
		h.app.Log.Info(fmt.Sprintf("histórico %s | desde: %d", source, h.since))
	} else {
		h.app.Log.Info(fmt.Sprintf("histórico | desde: %d", h.since))
	}

	for {
		if ctx.Err() != nil {
			return raws, texts, n, false
		}
		pageN := n
		pageTexts := append([]SourceText(nil), texts...)
		pageRaws := append([]model.Message(nil), raws...)
		pageOffset := offsetID
		res, err := h.api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
			Peer:     h.peer,
			OffsetID: offsetID,
			Limit:    100,
		})
		if err != nil {
			if ctx.Err() != nil {
				return pageRaws, pageTexts, pageN, false
			}
			return pageRaws, pageTexts, pageN, true
		}
		msgs := historyClasses(res)
		if len(msgs) == 0 {
			h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, 0, n))
			return raws, texts, n, true
		}
		stop := false
		for i, item := range msgs {
			if i > 0 || offsetID != 0 {
				if err := pause(ctx, messageGap); err != nil {
					h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), n))
					return pageRaws, pageTexts, pageN, false
				}
			}
			id, date, hasDate, text, _, _, _ := messageParts(item)
			if hasDate && int64(date) < h.since {
				stop = true
				break
			}
			if err := h.store(item); err != nil {
				h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), n))
				return pageRaws, pageTexts, pageN, false
			}
			if _, ok := item.(*tg.Message); ok {
				raw := model.Message{
					Meta: model.MessageMeta{ID: id, Source: source},
					Text: text,
				}
				if model.Accept(raw, keywords) {
					n++
					raws = append(raws, raw)
					texts = append(texts, SourceText{Source: source, Text: raw.Text})
				}
			}
		}
		h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), n))
		oldest, _, _, _, _, _, _ := messageParts(msgs[len(msgs)-1])
		finished := stop || oldest == 0 || oldest == offsetID || len(msgs) < 100
		if !finished {
			offsetID = oldest
		}
		if onPage != nil {
			onPage(cursor{OffsetID: offsetID, Accepted: n, Texts: append([]SourceText(nil), texts...)})
		}
		if finished {
			break
		}
	}
	return raws, texts, n, true
}

func (h telegramHistory) store(item tg.MessageClass) error {
	if h.app.DB == nil {
		return fmt.Errorf("banco ausente")
	}
	id, date, hasDate, text, media, peer, constructor := messageParts(item)
	if constructor == "" {
		return nil
	}
	peerType, peerID := peerParts(peer)
	raw, err := json.Marshal(item)
	if err != nil || len(raw) == 0 {
		raw = []byte(`{}`)
	}
	var when *int64
	if hasDate {
		v := int64(date)
		when = &v
	}
	var body *string
	if text != "" {
		body = &text
	}
	var mediaName *string
	if name := typeName(media); name != "" {
		mediaName = &name
	}
	row := h.entry
	row.ID = 0
	row.PeerType = peerType
	row.PeerID = peerID
	row.MessageID = int32(id)
	row.Constructor = constructor
	row.Date = when
	row.Text = body
	row.MediaConstructor = mediaName
	row.HasAttachment = hasAttachment(media)
	row.Raw = model.JSON(raw)
	row.ScannedAt = time.Now().Unix()
	err = h.app.DB.Gorm().Create(&row).Error
	if err != nil && strings.Contains(err.Error(), "uidx_raw_message") {
		return nil
	}
	return err
}

func historyChannel(peer tg.InputPeerClass) int64 {
	switch p := peer.(type) {
	case *tg.InputPeerChannel:
		return p.ChannelID
	case *tg.InputPeerChat:
		return p.ChatID
	case *tg.InputPeerUser:
		return p.UserID
	default:
		return 0
	}
}

func historyClasses(res tg.MessagesMessagesClass) []tg.MessageClass {
	switch m := res.(type) {
	case *tg.MessagesMessages:
		return m.Messages
	case *tg.MessagesMessagesSlice:
		return m.Messages
	case *tg.MessagesChannelMessages:
		return m.Messages
	default:
		return nil
	}
}

func messageParts(item tg.MessageClass) (id, date int, hasDate bool, text string, media tg.MessageMediaClass, peer tg.PeerClass, constructor string) {
	switch m := item.(type) {
	case *tg.Message:
		return m.ID, m.Date, true, m.Message, m.Media, m.PeerID, "message"
	case *tg.MessageService:
		return m.ID, m.Date, true, "", nil, m.PeerID, "messageService"
	case *tg.MessageEmpty:
		peer, _ := m.GetPeerID()
		return m.ID, 0, false, "", nil, peer, "messageEmpty"
	default:
		return 0, 0, false, "", nil, nil, ""
	}
}

func peerParts(peer tg.PeerClass) (string, int64) {
	switch p := peer.(type) {
	case *tg.PeerUser:
		return "user", p.UserID
	case *tg.PeerChat:
		return "chat", p.ChatID
	case *tg.PeerChannel:
		return "channel", p.ChannelID
	default:
		return "", 0
	}
}

type typeNamer interface{ TypeName() string }

func typeName(v any) string {
	n, ok := v.(typeNamer)
	if !ok || n == nil {
		return ""
	}
	return n.TypeName()
}

func hasAttachment(media tg.MessageMediaClass) bool {
	switch media.(type) {
	case nil, *tg.MessageMediaEmpty, *tg.MessageMediaWebPage:
		return false
	default:
		return true
	}
}

func fillDescriptions(ctx context.Context, app *app.Core, api *tg.Client, links []Link) {
	for i := range links {
		if ctx.Err() != nil {
			return
		}
		if links[i].Kind != KindUsername {
			continue
		}
		links[i].Description = describe(ctx, app, api, links[i].Normalized)
	}
}

func describe(ctx context.Context, app *app.Core, api *tg.Client, username string) string {
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
	if err != nil {
		return ""
	}
	switch p := res.Peer.(type) {
	case *tg.PeerChannel:
		ch := channelByID(res.Chats, p.ChannelID)
		if ch == nil {
			return ""
		}
		ent := entityChannel(ch)
		return about(ctx, app, api, ent, peerChannel(ch))
	case *tg.PeerChat:
		ch := chatByID(res.Chats, p.ChatID)
		if ch == nil {
			return ""
		}
		ent := entityChat(ch)
		return about(ctx, app, api, ent, &tg.InputPeerChat{ChatID: ch.ID})
	default:
		return ""
	}
}
