package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/nxxhx/telehunting-go/internal/log"
)

const (
	joinTries   = 3
	joinGap     = time.Second
	pageSize    = 100
	dialogPages = 50
)

// JoinObserver roda antes de cada channels.joinChannel. A func devolvida roda depois do RPC.
// O teste de rede usa para ver mais de um join em voo.
var JoinObserver func() func()

// Service traduz as chamadas do gotd para ChatInfo, Account e páginas de histórico.
// Não guarda estado por chamada: o pool do scan compartilha a mesma instância.
type Service struct {
	client *TelegramClient
	logger log.Logger
}

func NewService(client *TelegramClient, logger log.Logger) *Service {
	return &Service{client: client, logger: logger}
}

// Self devolve a conta da sessão.
func (s *Service) Self(ctx context.Context) (Account, error) {
	var account Account
	err := s.client.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		users, err := api.UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUserSelf{}})
		if err != nil {
			return err
		}
		for _, u := range users {
			user, ok := u.(*tg.User)
			if !ok {
				continue
			}
			account.ID = user.ID
			account.Username, _ = user.GetUsername()
			account.FirstName, _ = user.GetFirstName()
			account.LastName, _ = user.GetLastName()
			account.Phone, _ = user.GetPhone()
			account.Bot = user.Bot
			return nil
		}
		return fmt.Errorf("conta ausente")
	})
	return account, err
}

// GetChatList devolve os canais e grupos dos diálogos da conta, na ordem dos diálogos.
func (s *Service) GetChatList(ctx context.Context) ([]ChatInfo, error) {
	var out []ChatInfo
	err := s.client.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		seen := map[PeerKind]map[int64]struct{}{PeerChannel: {}, PeerChat: {}}
		return dialogs(ctx, api, func(chats []tg.ChatClass) bool {
			for _, c := range chats {
				var info ChatInfo
				switch ch := c.(type) {
				case *tg.Channel:
					info = channelInfo(ch)
				case *tg.Chat:
					info = chatInfo(ch)
				default:
					continue
				}
				if _, ok := seen[info.Type][info.ID]; ok {
					continue
				}
				seen[info.Type][info.ID] = struct{}{}
				out = append(out, info)
			}
			return false
		})
	})
	return out, err
}

// GetChatInfo procura id nos diálogos da conta e preenche a descrição.
// Kind PeerEither aceita canal ou grupo; o canal ganha do grupo com o mesmo id.
// Chat fora dos diálogos devolve ErrNotMember.
func (s *Service) GetChatInfo(ctx context.Context, id int64, kind PeerKind) (ChatInfo, error) {
	var info ChatInfo
	err := s.client.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		found, err := findDialog(ctx, api, id, kind)
		if err != nil {
			return err
		}
		found.Description = s.about(ctx, api, found)
		info = found
		return nil
	})
	return info, err
}

// ResolveLink resolve um username ou entra por um convite.
// Erro de RPC casa com ErrResolveFailed e mantém o texto do Telegram.
func (s *Service) ResolveLink(ctx context.Context, link Link) (ChatInfo, error) {
	var info ChatInfo
	err := s.client.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		var err error
		if link.Hash != "" {
			info, err = importInvite(ctx, api, link.Hash)
		} else {
			info, err = resolveUsername(ctx, api, link.Username)
		}
		info.label = link.Input
		return fail(ErrResolveFailed, err)
	})
	return info, err
}

// Join entra no canal, com até três tentativas separadas por um segundo.
// Já participante conta como sucesso. A última falha casa com ErrJoinFailed.
func (s *Service) Join(ctx context.Context, chat ChatInfo) error {
	label := chat.label
	if label == "" {
		label = chat.Username
	}
	return s.client.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		channel := &tg.InputChannel{ChannelID: chat.ID, AccessHash: chat.accessHash}
		var last error
		for try := 0; try < joinTries; try++ {
			if try > 0 {
				if err := pause(ctx, joinGap); err != nil {
					return err
				}
			}
			var done func()
			if JoinObserver != nil {
				done = JoinObserver()
			}
			_, err := api.ChannelsJoinChannel(ctx, channel)
			if done != nil {
				done()
			}
			if err == nil {
				s.logger.Info(fmt.Sprintf("join %s", label))
				return nil
			}
			if tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
				s.logger.Info(fmt.Sprintf("já participante %s", label))
				return nil
			}
			last = err
			s.logger.Info(fmt.Sprintf("join falhou %s: %v", label, err))
			s.logger.Warn(fmt.Sprintf("semente %s: %v", label, err))
		}
		if last == nil {
			last = ErrJoinFailed
		}
		return fail(ErrJoinFailed, last)
	})
}

// About devolve a descrição do canal ou do grupo. Falha vira texto vazio e uma linha de aviso.
func (s *Service) About(ctx context.Context, chat ChatInfo) string {
	var text string
	_ = s.client.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		text = s.about(ctx, api, chat)
		return nil
	})
	return text
}

// History pede as páginas a partir de from e entrega cada uma a page.
// O erro de page interrompe a leitura e volta como está.
func (s *Service) History(ctx context.Context, chat ChatInfo, from Cursor, page func(HistoryPage) error) error {
	return s.client.withAPI(ctx, func(ctx context.Context, api *tg.Client) error {
		offset := from.OffsetID
		for {
			res, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
				Peer:     chat.peer(),
				OffsetID: offset,
				Limit:    pageSize,
			})
			if err != nil {
				return err
			}
			classes := historyClasses(res)
			current := HistoryPage{Offset: offset, Messages: make([]Message, 0, len(classes))}
			for _, item := range classes {
				current.Messages = append(current.Messages, message(item))
			}
			if len(classes) == 0 {
				current.Last = true
				return page(current)
			}
			oldest := current.Messages[len(current.Messages)-1].ID
			current.Last = oldest == 0 || oldest == offset || len(classes) < pageSize
			current.Next = Cursor{OffsetID: oldest}
			if err := page(current); err != nil {
				return err
			}
			if current.Last {
				return nil
			}
			offset = oldest
		}
	})
}

func (s *Service) about(ctx context.Context, api *tg.Client, chat ChatInfo) string {
	switch chat.Type {
	case PeerChannel:
		full, err := api.ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: chat.ID, AccessHash: chat.accessHash})
		if err != nil {
			s.logger.Warn(fmt.Sprintf("about %d: %v", chat.ID, err))
			return ""
		}
		if f, ok := full.FullChat.(*tg.ChannelFull); ok {
			return f.About
		}
	case PeerChat:
		full, err := api.MessagesGetFullChat(ctx, chat.ID)
		if err != nil {
			s.logger.Warn(fmt.Sprintf("about %d: %v", chat.ID, err))
			return ""
		}
		if f, ok := full.FullChat.(*tg.ChatFull); ok {
			return f.About
		}
	}
	return ""
}

// dialogs pagina messages.getDialogs até visit devolver true, a lista acabar ou 50 páginas.
func dialogs(ctx context.Context, api *tg.Client, visit func(chats []tg.ChatClass) bool) error {
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	var offsetID, offsetDate int
	for page := 0; page < dialogPages; page++ {
		res, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetDate: offsetDate,
			OffsetID:   offsetID,
			OffsetPeer: offsetPeer,
			Limit:      pageSize,
		})
		if err != nil {
			return err
		}
		mod, ok := res.AsModified()
		if !ok {
			return nil
		}
		chats := mod.GetChats()
		if visit(chats) {
			return nil
		}
		list := mod.GetDialogs()
		_, sliced := res.(*tg.MessagesDialogsSlice)
		if !sliced || len(list) == 0 || len(list) < pageSize {
			return nil
		}
		next, at, ok := nextOffset(list[len(list)-1], mod.GetMessages(), chats, mod.GetUsers())
		if !ok {
			return nil
		}
		offsetPeer = next
		offsetID = at.id
		offsetDate = at.date
	}
	return nil
}

func findDialog(ctx context.Context, api *tg.Client, id int64, kind PeerKind) (ChatInfo, error) {
	var found, chat ChatInfo
	var hasChat, done bool
	err := dialogs(ctx, api, func(chats []tg.ChatClass) bool {
		info, ok := pick(chats, id, kind)
		if !ok {
			return false
		}
		if info.Type == PeerChannel {
			found, done = info, true
			return true
		}
		if !hasChat {
			chat, hasChat = info, true
		}
		if kind == PeerChat {
			found, done = chat, true
			return true
		}
		return false
	})
	if err != nil {
		return ChatInfo{}, err
	}
	if done {
		return found, nil
	}
	if hasChat && kind != PeerChannel {
		return chat, nil
	}
	return ChatInfo{}, ErrNotMember
}

type offset struct {
	id   int
	date int
}

func nextOffset(dialog tg.DialogClass, messages []tg.MessageClass, chats []tg.ChatClass, users []tg.UserClass) (tg.InputPeerClass, offset, bool) {
	d, ok := dialog.(*tg.Dialog)
	if !ok || d.Peer == nil {
		return nil, offset{}, false
	}
	peer, ok := inputFromPeer(d.Peer, chats, users)
	if !ok {
		return nil, offset{}, false
	}
	when := 0
	for _, m := range messages {
		msg, ok := m.(*tg.Message)
		if ok && msg.ID == d.TopMessage {
			when = msg.Date
			break
		}
	}
	return peer, offset{id: d.TopMessage, date: when}, true
}

func pick(chats []tg.ChatClass, id int64, kind PeerKind) (ChatInfo, bool) {
	if kind != PeerChat {
		for _, c := range chats {
			ch, ok := c.(*tg.Channel)
			if ok && ch.ID == id {
				return channelInfo(ch), true
			}
		}
	}
	if kind == PeerChannel {
		return ChatInfo{}, false
	}
	for _, c := range chats {
		ch, ok := c.(*tg.Chat)
		if ok && ch.ID == id {
			return chatInfo(ch), true
		}
	}
	return ChatInfo{}, false
}

func resolveUsername(ctx context.Context, api *tg.Client, username string) (ChatInfo, error) {
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
	if err != nil {
		return ChatInfo{}, err
	}
	switch p := res.Peer.(type) {
	case *tg.PeerChannel:
		ch := channelByID(res.Chats, p.ChannelID)
		if ch == nil {
			return ChatInfo{}, fmt.Errorf("canal ausente")
		}
		return channelInfo(ch), nil
	case *tg.PeerChat:
		ch := chatByID(res.Chats, p.ChatID)
		if ch == nil {
			return ChatInfo{}, fmt.Errorf("chat ausente")
		}
		return chatInfo(ch), nil
	case *tg.PeerUser:
		u := userByID(res.Users, p.UserID)
		if u == nil {
			return ChatInfo{}, fmt.Errorf("usuário ausente")
		}
		return userInfo(u), nil
	default:
		return ChatInfo{}, fmt.Errorf("tipo desconhecido")
	}
}

func importInvite(ctx context.Context, api *tg.Client, hash string) (ChatInfo, error) {
	var last error
	for try := 0; try < joinTries; try++ {
		if try > 0 {
			if err := pause(ctx, joinGap); err != nil {
				return ChatInfo{}, err
			}
		}
		upd, err := api.MessagesImportChatInvite(ctx, hash)
		if err == nil || tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
			info, ok := fromUpdates(upd)
			if !ok {
				return ChatInfo{}, fmt.Errorf("tipo desconhecido")
			}
			return info, nil
		}
		last = err
	}
	return ChatInfo{}, last
}

// fromUpdates ainda não lê o chat do convite: todo joinchat termina em tipo desconhecido.
func fromUpdates(tg.UpdatesClass) (ChatInfo, bool) {
	return ChatInfo{}, false
}

func channelInfo(ch *tg.Channel) ChatInfo {
	username, _ := ch.GetUsername()
	display := ch.Title
	if display == "" {
		display = fmt.Sprintf("Channel(%d)", ch.ID)
	}
	return ChatInfo{ID: ch.ID, Type: PeerChannel, Title: ch.Title, Username: username, Display: display, accessHash: ch.AccessHash}
}

func chatInfo(ch *tg.Chat) ChatInfo {
	display := ch.Title
	if display == "" {
		display = fmt.Sprintf("Channel(%d)", ch.ID)
	}
	return ChatInfo{ID: ch.ID, Type: PeerChat, Title: ch.Title, Display: display}
}

func userInfo(u *tg.User) ChatInfo {
	username, _ := u.GetUsername()
	first, _ := u.GetFirstName()
	display := fmt.Sprintf("User(%d)", u.ID)
	if username != "" {
		display = "@" + username
	}
	return ChatInfo{ID: u.ID, Type: PeerUser, Title: first, Username: username, Display: display, accessHash: u.AccessHash}
}

func channelByID(chats []tg.ChatClass, id int64) *tg.Channel {
	for _, c := range chats {
		ch, ok := c.(*tg.Channel)
		if ok && ch.ID == id {
			return ch
		}
	}
	return nil
}

func chatByID(chats []tg.ChatClass, id int64) *tg.Chat {
	for _, c := range chats {
		ch, ok := c.(*tg.Chat)
		if ok && ch.ID == id {
			return ch
		}
	}
	return nil
}

func userByID(users []tg.UserClass, id int64) *tg.User {
	for _, u := range users {
		user, ok := u.(*tg.User)
		if ok && user.ID == id {
			return user
		}
	}
	return nil
}

func inputFromPeer(peer tg.PeerClass, chats []tg.ChatClass, users []tg.UserClass) (tg.InputPeerClass, bool) {
	switch p := peer.(type) {
	case *tg.PeerChannel:
		ch := channelByID(chats, p.ChannelID)
		if ch == nil {
			return nil, false
		}
		return &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, true
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}, true
	case *tg.PeerUser:
		u := userByID(users, p.UserID)
		if u == nil {
			return nil, false
		}
		return &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}, true
	default:
		return nil, false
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

func message(item tg.MessageClass) Message {
	var out Message
	var media tg.MessageMediaClass
	var peer tg.PeerClass
	switch m := item.(type) {
	case *tg.Message:
		out = Message{ID: m.ID, Date: m.Date, HasDate: true, Text: m.Message, Constructor: "message"}
		media, peer = m.Media, m.PeerID
	case *tg.MessageService:
		out = Message{ID: m.ID, Date: m.Date, HasDate: true, Constructor: "messageService"}
		peer = m.PeerID
	case *tg.MessageEmpty:
		out = Message{ID: m.ID, Constructor: "messageEmpty"}
		peer, _ = m.GetPeerID()
	default:
		return Message{}
	}
	out.PeerType, out.PeerID = peerParts(peer)
	out.MediaConstructor = typeName(media)
	out.HasAttachment = hasAttachment(media)
	raw, err := json.Marshal(item)
	if err != nil || len(raw) == 0 {
		raw = []byte(`{}`)
	}
	out.Raw = raw
	return out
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

func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
