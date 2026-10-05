package scan

import (
	"context"
	"fmt"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/nxxhx/telehunting-go/core"
	"github.com/nxxhx/telehunting-go/core/models"
)

const messageGap = 100 * time.Millisecond

// BeforeHistory runs before messages.getHistory. The network test blocks one chat here.
var BeforeHistory func(channelID int64)

func readHistory(ctx context.Context, app *core.Core, api *tg.Client, peer tg.InputPeerClass, display string) (int, []SourceText) {
	if peer == nil || app == nil {
		return 0, nil
	}
	if BeforeHistory != nil {
		BeforeHistory(historyChannel(peer))
	}
	if ctx.Err() != nil {
		return 0, nil
	}
	max := app.Config.Messages.Limit.Max
	keywords := app.Config.Messages.Keywords
	linksOnly := app.Config.Messages.LinksOnly
	var accepted int
	var texts []SourceText
	var offsetID int
	if display != "" {
		app.Log.Info(fmt.Sprintf("histórico %s | limite: %d", display, max))
	} else {
		app.Log.Info(fmt.Sprintf("histórico | limite: %d", max))
	}

	for accepted < max {
		if ctx.Err() != nil {
			return accepted, texts
		}
		pageOffset := offsetID
		res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
			Peer:     peer,
			OffsetID: offsetID,
			Limit:    100,
		})
		if err != nil {
			if d, ok := tgerr.AsFloodWait(err); ok {
				_ = app.Wait(ctx, d)
			}
			return accepted, texts
		}
		msgs := historyMessages(res)
		if len(msgs) == 0 {
			app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, 0, accepted))
			return accepted, texts
		}
		for i, msg := range msgs {
			if accepted >= max {
				break
			}
			if i > 0 || offsetID != 0 {
				if err := pause(ctx, messageGap); err != nil {
					app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), accepted))
					return accepted, texts
				}
			}
			raw := models.RawMessage{
				Meta: models.MessageMeta{ID: msg.ID, Source: display},
				Text: msg.Message,
			}
			if !models.Accept(raw, keywords, linksOnly) {
				continue
			}
			accepted++
			texts = append(texts, SourceText{Source: raw.Meta.Source, Text: raw.Text})
		}
		app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", pageOffset, len(msgs), accepted))
		oldest := msgs[len(msgs)-1].ID
		if oldest == 0 || oldest == offsetID || len(msgs) < 100 {
			break
		}
		offsetID = oldest
	}
	return accepted, texts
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

func fillDescriptions(ctx context.Context, app *core.Core, api *tg.Client, links []Link) {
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

func describe(ctx context.Context, app *core.Core, api *tg.Client, username string) string {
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
