package scan

import (
	"context"
	"fmt"
	"time"

	"github.com/gotd/td/tg"
	"github.com/nxxhx/telehunting-go/core/contracts"
	"github.com/nxxhx/telehunting-go/core/models"
	"github.com/nxxhx/telehunting-go/internal/app"
)

const messageGap = 100 * time.Millisecond

// BeforeHistory runs before messages.getHistory. The network test blocks one chat here.
var BeforeHistory func(channelID int64)

var _ contracts.History = telegramHistory{}

type telegramHistory struct {
	app  *app.Core
	api  *tg.Client
	peer tg.InputPeerClass
}

func readHistory(ctx context.Context, app *app.Core, api *tg.Client, peer tg.InputPeerClass, display string, start cursor, onPage func(cursor)) (int, []SourceText, bool) {
	max := 0
	var keywords []string
	linksOnly := false
	if app != nil {
		max = app.Config.Messages.Limit.Max
		keywords = app.Config.Messages.Keywords
		linksOnly = app.Config.Messages.LinksOnly
	}
	h := telegramHistory{app: app, api: api, peer: peer}
	_, texts, n, done := h.pull(ctx, display, max, keywords, linksOnly, start, onPage)
	return n, texts, done
}

func (h telegramHistory) Read(ctx context.Context, source string, limit int, keywords []string, linksOnly bool) ([]models.RawMessage, error) {
	raws, _, _, _ := h.pull(ctx, source, limit, keywords, linksOnly, cursor{}, nil)
	return raws, nil
}

func (h telegramHistory) pull(ctx context.Context, source string, limit int, keywords []string, linksOnly bool, start cursor, onPage func(cursor)) ([]models.RawMessage, []SourceText, int, bool) {
	if h.peer == nil || h.app == nil {
		return nil, nil, 0, true
	}
	if BeforeHistory != nil {
		BeforeHistory(historyChannel(h.peer))
	}
	texts := append([]SourceText(nil), start.Texts...)
	n := start.Accepted
	offsetID := start.OffsetID
	var raws []models.RawMessage
	if ctx.Err() != nil {
		return raws, texts, n, false
	}
	if source != "" {
		h.app.Log.Info(fmt.Sprintf("histórico %s | limite: %d", source, limit))
	} else {
		h.app.Log.Info(fmt.Sprintf("histórico | limite: %d", limit))
	}

	for n < limit {
		if ctx.Err() != nil {
			return raws, texts, n, false
		}
		pageN := n
		pageTexts := append([]SourceText(nil), texts...)
		pageRaws := append([]models.RawMessage(nil), raws...)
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
		msgs := historyMessages(res)
		if len(msgs) == 0 {
			h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, 0, n))
			return raws, texts, n, true
		}
		for i, msg := range msgs {
			if n >= limit {
				break
			}
			if i > 0 || offsetID != 0 {
				if err := pause(ctx, messageGap); err != nil {
					h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), n))
					return pageRaws, pageTexts, pageN, false
				}
			}
			raw := models.RawMessage{
				Meta: models.MessageMeta{ID: msg.ID, Source: source},
				Text: msg.Message,
			}
			if !models.Accept(raw, keywords, linksOnly) {
				continue
			}
			n++
			raws = append(raws, raw)
			texts = append(texts, SourceText{Source: source, Text: raw.Text})
		}
		h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), n))
		oldest := msgs[len(msgs)-1].ID
		finished := oldest == 0 || oldest == offsetID || len(msgs) < 100 || n >= limit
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

func historyMessages(res tg.MessagesMessagesClass) []*tg.Message {
	var raw []tg.MessageClass
	switch m := res.(type) {
	case *tg.MessagesMessages:
		raw = m.Messages
	case *tg.MessagesMessagesSlice:
		raw = m.Messages
	case *tg.MessagesChannelMessages:
		raw = m.Messages
	default:
		return nil
	}
	out := make([]*tg.Message, 0, len(raw))
	for _, item := range raw {
		msg, ok := item.(*tg.Message)
		if ok {
			out = append(out, msg)
		}
	}
	return out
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
