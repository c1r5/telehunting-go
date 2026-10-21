package scan

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nxxhx/telehunting-go/core/contracts"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"gorm.io/gorm/clause"
)

const messageGap = 100 * time.Millisecond

// BeforeHistory runs before messages.getHistory. The network test blocks one chat here.
var BeforeHistory func(channelID int64)

var errHistoryDone = errors.New("histórico encerrado")

var _ contracts.History = telegramHistory{}

type telegramHistory struct {
	app    *runner
	chat   telegram.ChatInfo
	since  int64
	scanID string
	entry  model.RawMessage
}

func readHistory(ctx context.Context, app *runner, chat telegram.ChatInfo, display string, since int64, entry model.RawMessage, start cursor, onPage func(cursor)) (int, []SourceText, bool) {
	var keywords []string
	if app != nil {
		keywords = app.Config.Messages.Keywords
	}
	h := telegramHistory{app: app, chat: chat, since: since, scanID: entry.ScanID, entry: entry}
	_, texts, n, done := h.pull(ctx, display, keywords, start, onPage)
	return n, texts, done
}

func (h telegramHistory) Read(ctx context.Context, source string, since int64, keywords []string) ([]model.Message, error) {
	h.since = since
	raws, _, _, _ := h.pull(ctx, source, keywords, cursor{}, nil)
	return raws, nil
}

func (h telegramHistory) pull(ctx context.Context, source string, keywords []string, start cursor, onPage func(cursor)) ([]model.Message, []SourceText, int, bool) {
	if h.chat.ID == 0 || h.app == nil {
		return nil, nil, 0, true
	}
	if BeforeHistory != nil {
		BeforeHistory(h.chat.ID)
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

	aborted := false
	err := h.app.Telegram.History(ctx, h.chat, telegram.Cursor{OffsetID: offsetID}, func(page telegram.HistoryPage) error {
		if ctx.Err() != nil {
			aborted = true
			return errHistoryDone
		}
		pageN := n
		pageTexts := append([]SourceText(nil), texts...)
		pageRaws := append([]model.Message(nil), raws...)
		abort := func() error {
			h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", page.Offset, len(page.Messages), n))
			n, texts, raws = pageN, pageTexts, pageRaws
			aborted = true
			return errHistoryDone
		}
		if len(page.Messages) == 0 {
			h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", page.Offset, 0, n))
			return nil
		}
		stop := false
		for i, item := range page.Messages {
			if i > 0 || page.Offset != 0 {
				if err := pause(ctx, messageGap); err != nil {
					return abort()
				}
			}
			if item.HasDate && int64(item.Date) < h.since {
				stop = true
				break
			}
			if err := h.store(item); err != nil {
				return abort()
			}
			if item.Constructor == "message" {
				raw := model.Message{
					Meta: model.MessageMeta{ID: item.ID, Source: source},
					Text: item.Text,
				}
				if model.Accept(raw, keywords) {
					n++
					raws = append(raws, raw)
					texts = append(texts, SourceText{Source: source, Text: raw.Text})
				}
			}
		}
		h.app.Log.Info(fmt.Sprintf("página offset: %d | brutas: %d | aceitas: %d", page.Offset, len(page.Messages), n))
		finished := stop || page.Last
		if !finished {
			offsetID = page.Next.OffsetID
		}
		if onPage != nil {
			onPage(cursor{OffsetID: offsetID, Accepted: n, Texts: append([]SourceText(nil), texts...)})
		}
		if finished {
			return errHistoryDone
		}
		return nil
	})
	if aborted || (err != nil && !errors.Is(err, errHistoryDone) && ctx.Err() != nil) {
		return raws, texts, n, false
	}
	return raws, texts, n, true
}

func (h telegramHistory) store(item telegram.Message) error {
	if h.app.DB == nil {
		return fmt.Errorf("banco ausente")
	}
	if item.Constructor == "" {
		return nil
	}
	var when *int64
	if item.HasDate {
		v := int64(item.Date)
		when = &v
	}
	var body *string
	if item.Text != "" {
		text := item.Text
		body = &text
	}
	var mediaName *string
	if item.MediaConstructor != "" {
		name := item.MediaConstructor
		mediaName = &name
	}
	row := h.entry
	row.ID = 0
	row.PeerType = item.PeerType
	row.PeerID = item.PeerID
	row.MessageID = int32(item.ID)
	row.Constructor = item.Constructor
	row.Date = when
	row.Text = body
	row.MediaConstructor = mediaName
	row.HasAttachment = item.HasAttachment
	row.Raw = model.JSON(item.Raw)
	row.ScannedAt = time.Now().Unix()
	return h.app.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "peer_type"},
			{Name: "peer_id"},
			{Name: "message_id"},
		},
		DoNothing: true,
	}).Create(&row).Error
}

func fillDescriptions(ctx context.Context, app *runner, links []Link) {
	for i := range links {
		if ctx.Err() != nil {
			return
		}
		if links[i].Kind != KindUsername {
			continue
		}
		links[i].Description = describe(ctx, app, links[i].Normalized)
	}
}

func describe(ctx context.Context, app *runner, username string) string {
	chat, err := app.Telegram.ResolveLink(ctx, telegram.Link{Username: username})
	if err != nil {
		return ""
	}
	if chat.Type != telegram.PeerChannel && chat.Type != telegram.PeerChat {
		return ""
	}
	return app.Telegram.About(ctx, chat)
}
