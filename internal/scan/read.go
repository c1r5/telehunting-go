package scan

import (
	"context"
	"fmt"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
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

func readHistory(ctx context.Context, app *app.Core, api *tg.Client, peer tg.InputPeerClass, display string) (int, []SourceText) {
	max := 0
	var keywords []string
	linksOnly := false
	if app != nil {
		max = app.Config.Messages.Limit.Max
		keywords = app.Config.Messages.Keywords
		linksOnly = app.Config.Messages.LinksOnly
	}
	history := telegramHistory{app: app, api: api, peer: peer}
	raws, _ := history.Read(ctx, display, max, keywords, linksOnly)
	texts := make([]SourceText, 0, len(raws))
	for _, raw := range raws {
		texts = append(texts, SourceText{Source: raw.Meta.Source, Text: raw.Text})
	}
	return len(texts), texts
}

func (h telegramHistory) Read(ctx context.Context, source string, limit int, keywords []string, linksOnly bool) ([]models.RawMessage, error) {
	if h.peer == nil || h.app == nil {
		return nil, nil
	}
	if BeforeHistory != nil {
		BeforeHistory(historyChannel(h.peer))
	}
	if ctx.Err() != nil {
		return nil, nil
	}
	var accepted []models.RawMessage
	var offsetID int
	if source != "" {
		h.app.Log.Info(fmt.Sprintf("histórico %s | limite: %d", source, limit))
	} else {
		h.app.Log.Info(fmt.Sprintf("histórico | limite: %d", limit))
	}

	for len(accepted) < limit {
		if ctx.Err() != nil {
			return accepted, nil
		}
		pageOffset := offsetID
		res, err := h.api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
			Peer:     h.peer,
			OffsetID: offsetID,
			Limit:    100,
		})
		if err != nil {
			if d, ok := tgerr.AsFloodWait(err); ok {
				_ = h.app.Wait(ctx, d)
			}
			return accepted, nil
		}
		msgs := historyMessages(res)
		if len(msgs) == 0 {
			h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, 0, len(accepted)))
			return accepted, nil
		}
		for i, msg := range msgs {
			if len(accepted) >= limit {
				break
			}
			if i > 0 || offsetID != 0 {
				if err := pause(ctx, messageGap); err != nil {
					h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), len(accepted)))
					return accepted, nil
				}
			}
			raw := models.RawMessage{
				Meta: models.MessageMeta{ID: msg.ID, Source: source},
				Text: msg.Message,
			}
			if !models.Accept(raw, keywords, linksOnly) {
				continue
			}
			accepted = append(accepted, raw)
		}
		h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), len(accepted)))
		oldest := msgs[len(msgs)-1].ID
		if oldest == 0 || oldest == offsetID || len(msgs) < 100 {
			break
		}
		offsetID = oldest
	}
	return accepted, nil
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
