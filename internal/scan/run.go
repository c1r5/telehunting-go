package scan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/nxxhx/telehunting-go/internal/app"
)

const (
	joinTries = 3
	poolSize  = 4
	seedGap   = time.Second
	pageSize  = 100
)

var errNotMember = errors.New("ausente")

// Entity é o metadado público de uma semente.
type Entity struct {
	ID          int64  `json:"id"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Username    string `json:"username"`
	Display     string `json:"display"`
	Description string `json:"description"`
}

// Entry é um chat escaneado no JSON.
type Entry struct {
	Input        string  `json:"input"`
	Normalized   string  `json:"normalized"`
	Depth        int     `json:"depth"`
	From         string  `json:"from"`
	Joined       bool    `json:"joined"`
	MessagesRead int     `json:"messages_read"`
	Entity       *Entity `json:"entity"`
	Error        string  `json:"error"`
}

// Report é o JSON do scan.
type Report struct {
	Depth   int     `json:"depth"`
	Entries []Entry `json:"entries"`
	Links   []Link  `json:"links"`
	Valid   int     `json:"-"`
}

type parsed struct {
	seed Seed
	ok   bool
	view Entry
}

// Override substitui max e keywords depois que o config foi lido.
// Max 0 deixa o max carregado. HasKeywords true troca a lista, mesmo vazia.
type Override struct {
	Max         int
	Keywords    []string
	HasKeywords bool
}

// Run lê o config, resolve as sementes e os links até o nível pedido.
// Cancelar ctx devolve o que já foi resolvido e err nil.
func Run(ctx context.Context, opt app.Options, raw []string, depth int, over Override) (Report, error) {
	opened, err := app.Open(opt)
	if err != nil {
		return Report{}, err
	}
	if over.Max > 0 {
		opened.Config.Messages.Limit.Max = over.Max
	}
	if over.HasKeywords {
		words := over.Keywords
		if words == nil {
			words = []string{}
		}
		opened.Config.Messages.Keywords = words
	}

	seen := map[string]struct{}{}
	items := make([]parsed, 0, len(raw))
	valid := 0
	for _, in := range raw {
		seed, err := Parse(in)
		if err != nil {
			opened.Log.Info(fmt.Sprintf("semente inválida: %s", in))
			items = append(items, parsed{view: Entry{Input: in, Error: ErrInvalid.Error()}})
			continue
		}
		if _, ok := seen[seed.Normalized]; ok {
			opened.Log.Info(fmt.Sprintf("semente repetida: %s", seed.Normalized))
			continue
		}
		seen[seed.Normalized] = struct{}{}
		opened.Log.Info(fmt.Sprintf("semente aceita: %s", seed.Normalized))
		items = append(items, parsed{seed: seed, ok: true, view: Entry{Input: seed.Input, Normalized: seed.Normalized}})
		valid++
	}

	report := Report{Depth: depth, Entries: []Entry{}, Links: []Link{}, Valid: valid}
	if valid == 0 {
		for _, item := range items {
			opened.Log.Info(operationLine(item.view, "skipped", 0, 0, false, false))
			report.Entries = append(report.Entries, item.view)
		}
		sortEntries(report.Entries)
		return report, nil
	}

	var texts []SourceText
	err = opened.Run(ctx, func(ctx context.Context, client *telegram.Client) error {
		api := client.API()
		defer func() {
			report.Links = CollectLinks(texts)
			if report.Links == nil {
				report.Links = []Link{}
			}
			fillDescriptions(ctx, opened, api, report.Links)
			copyScannedDescriptions(report.Links, report.Entries)
			sortEntries(report.Entries)
		}()
		return walk(ctx, opened, api, items, seen, depth, &report, &texts)
	})
	if err != nil && ctx.Err() == nil {
		return Report{}, err
	}
	if report.Links == nil {
		report.Links = []Link{}
	}
	if report.Entries == nil {
		report.Entries = []Entry{}
	}
	return report, nil
}

type scanned struct {
	index   int
	entry   Entry
	texts   []SourceText
	include bool
}

func walk(ctx context.Context, app *app.Core, api *tg.Client, items []parsed, seen map[string]struct{}, limit int, report *Report, texts *[]SourceText) error {
	level := 0
	current := items
	for {
		if len(current) == 0 {
			return nil
		}
		app.Log.Info(fmt.Sprintf("onda %d | alvos: %d", level, len(current)))
		batch := runWave(ctx, app, api, current)
		slices.SortFunc(batch, func(a, b scanned) int { return cmp.Compare(a.index, b.index) })
		mentions := map[string]*mention{}
		included := 0
		for _, item := range batch {
			if !item.include {
				continue
			}
			included++
			report.Entries = append(report.Entries, item.entry)
			*texts = append(*texts, item.texts...)
			for _, src := range item.texts {
				noteMentions(src.Text, item.entry.Normalized, mentions)
			}
		}
		var next []parsed
		if ctx.Err() == nil && level < limit {
			next = schedule(mentions, seen, level+1)
		}
		app.Log.Info(fmt.Sprintf("onda %d | entradas: %d | links novos: %d", level, included, len(next)))
		if ctx.Err() != nil || level >= limit || len(next) == 0 {
			return nil
		}
		current = next
		level++
	}
}

type waveJob struct {
	index int
	item  parsed
}

func runWave(ctx context.Context, app *app.Core, api *tg.Client, items []parsed) []scanned {
	jobs := make(chan waveJob)
	out := make(chan scanned)
	var wg sync.WaitGroup
	n := poolSize
	if n > len(items) {
		n = len(items)
	}
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				got := scanItem(ctx, app, api, job.item)
				got.index = job.index
				out <- got
			}
		}()
	}
	go func() {
		defer close(jobs)
		for i, item := range items {
			select {
			case <-ctx.Done():
				return
			case jobs <- waveJob{index: i, item: item}:
			}
		}
	}()
	go func() {
		wg.Wait()
		close(out)
	}()
	batch := make([]scanned, 0, len(items))
	for item := range out {
		batch = append(batch, item)
	}
	return batch
}

func scanItem(ctx context.Context, app *app.Core, api *tg.Client, item parsed) scanned {
	if app == nil {
		return scanned{}
	}
	if ctx.Err() != nil {
		app.Log.Info(operationLine(item.view, "skipped", 0, 0, false, item.ok))
		return scanned{}
	}
	if !item.ok {
		app.Log.Info(operationLine(item.view, "skipped", 0, 0, false, false))
		return scanned{entry: item.view, include: true}
	}
	start := time.Now()
	view, peer, history, err := resolve(ctx, app, api, item.seed)
	view.Depth = item.view.Depth
	view.From = item.view.From
	if err != nil {
		app.Log.Info(operationLine(view, "skipped", 0, time.Since(start), true, true))
		return scanned{}
	}
	var texts []SourceText
	if history {
		display := ""
		if view.Entity != nil {
			display = view.Entity.Display
		}
		n, more := readHistory(ctx, app, api, peer, display)
		view.MessagesRead = n
		texts = more
	}
	status := "success"
	if view.Error != "" {
		status = "failed"
	}
	app.Log.Info(operationLine(view, status, len(CollectLinks(texts)), time.Since(start), true, true))
	return scanned{entry: view, texts: texts, include: true}
}

func schedule(mentions map[string]*mention, seen map[string]struct{}, depth int) []parsed {
	found := followUps(mentions, seen)
	out := make([]parsed, 0, len(found))
	for _, item := range found {
		seed, err := Parse(item.raw)
		if err != nil {
			continue
		}
		if _, ok := seen[seed.Normalized]; ok {
			continue
		}
		seen[seed.Normalized] = struct{}{}
		out = append(out, parsed{
			seed: seed,
			ok:   true,
			view: Entry{
				Input:      seed.Input,
				Normalized: seed.Normalized,
				Depth:      depth,
				From:       item.from,
			},
		})
	}
	return out
}

func resolve(ctx context.Context, app *app.Core, api *tg.Client, seed Seed) (Entry, tg.InputPeerClass, bool, error) {
	view := Entry{Input: seed.Input, Normalized: seed.Normalized}
	if app != nil {
		app.Log.Info(fmt.Sprintf("resolvendo %s", seed.Input))
	}
	if seed.Kind == KindID {
		peer, ent, err := findDialog(ctx, api, seed)
		if err != nil {
			if ctx.Err() != nil {
				return view, nil, false, ctx.Err()
			}
			if !errors.Is(err, errNotMember) {
				app.Log.Warn(fmt.Sprintf("semente %s: %v", seed.Input, err))
			}
			view.Error = "conta não está no canal"
			return view, nil, false, nil
		}
		ent.Description = about(ctx, app, api, ent, peer)
		view.Entity = ent
		view.Joined = true
		if app != nil {
			app.Log.Info(fmt.Sprintf("já participante %s", seed.Input))
		}
		return view, peer, true, nil
	}

	peer, ent, kind, err := resolveUsername(ctx, api, seed)
	if err != nil {
		if ctx.Err() != nil {
			return view, nil, false, ctx.Err()
		}
		app.Log.Warn(fmt.Sprintf("semente %s: %v", seed.Input, err))
		view.Error = "resolução falhou"
		return view, nil, false, nil
	}
	switch kind {
	case "user":
		view.Entity = ent
		return view, peer, true, nil
	case "channel":
		username := ent.Username
		if username == "" {
			view.Entity = ent
			view.Error = "canal sem username"
			return view, nil, false, nil
		}
		if err := join(ctx, app, api, seed.Input, &tg.InputChannel{ChannelID: ent.ID, AccessHash: accessHash(peer)}); err != nil {
			if ctx.Err() != nil {
				return view, nil, false, ctx.Err()
			}
			view.Entity = ent
			view.Error = "join falhou"
			return view, nil, false, nil
		}
		ent.Description = about(ctx, app, api, ent, peer)
		view.Entity = ent
		view.Joined = true
		return view, peer, true, nil
	case "chat":
		if ent.Username == "" {
			view.Entity = ent
			view.Error = "grupo sem username"
			return view, nil, false, nil
		}
		view.Entity = ent
		view.Error = "grupo sem join por username"
		return view, nil, false, nil
	default:
		view.Error = "tipo desconhecido"
		return view, nil, false, nil
	}
}

// JoinObserver runs before each channels.joinChannel. The returned func runs after the RPC.
// The network test uses it to see more than one join in flight.
var JoinObserver func() func()

func join(ctx context.Context, app *app.Core, api *tg.Client, input string, channel *tg.InputChannel) error {
	var last error
	for try := 0; try < joinTries; try++ {
		if try > 0 {
			if err := pause(ctx, seedGap); err != nil {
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
			app.Log.Info(fmt.Sprintf("join %s", input))
			return nil
		}
		if tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
			app.Log.Info(fmt.Sprintf("já participante %s", input))
			return nil
		}
		last = err
		app.Log.Info(fmt.Sprintf("join falhou %s: %v", input, err))
		app.Log.Warn(fmt.Sprintf("semente %s: %v", input, err))
		if d, ok := tgerr.AsFloodWait(err); ok {
			if err := app.Wait(ctx, d); err != nil {
				return err
			}
		}
	}
	if last == nil {
		last = fmt.Errorf("join falhou")
	}
	return last
}

func resolveUsername(ctx context.Context, api *tg.Client, seed Seed) (tg.InputPeerClass, *Entity, string, error) {
	username := seed.Normalized
	if seed.Kind == KindJoinchat {
		upd, err := importInvite(ctx, api, seed.Hash)
		if err != nil {
			return nil, nil, "", err
		}
		peer, ent, kind := fromUpdates(upd)
		if peer == nil {
			return nil, nil, "", fmt.Errorf("tipo desconhecido")
		}
		return peer, ent, kind, nil
	}
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
	if err != nil {
		return nil, nil, "", err
	}
	switch p := res.Peer.(type) {
	case *tg.PeerChannel:
		ch := channelByID(res.Chats, p.ChannelID)
		if ch == nil {
			return nil, nil, "", fmt.Errorf("canal ausente")
		}
		return peerChannel(ch), entityChannel(ch), "channel", nil
	case *tg.PeerChat:
		ch := chatByID(res.Chats, p.ChatID)
		if ch == nil {
			return nil, nil, "", fmt.Errorf("chat ausente")
		}
		return &tg.InputPeerChat{ChatID: ch.ID}, entityChat(ch), "chat", nil
	case *tg.PeerUser:
		u := userByID(res.Users, p.UserID)
		if u == nil {
			return nil, nil, "", fmt.Errorf("usuário ausente")
		}
		return peerUser(u), entityUser(u), "user", nil
	default:
		return nil, nil, "", fmt.Errorf("tipo desconhecido")
	}
}

func importInvite(ctx context.Context, api *tg.Client, hash string) (tg.UpdatesClass, error) {
	var last error
	for try := 0; try < joinTries; try++ {
		if try > 0 {
			if err := pause(ctx, seedGap); err != nil {
				return nil, err
			}
		}
		upd, err := api.MessagesImportChatInvite(ctx, hash)
		if err == nil || tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
			return upd, nil
		}
		last = err
		if d, ok := tgerr.AsFloodWait(err); ok {
			if err := pause(ctx, d); err != nil {
				return nil, err
			}
		}
	}
	return nil, last
}

func findDialog(ctx context.Context, api *tg.Client, seed Seed) (tg.InputPeerClass, *Entity, error) {
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	var offsetID, offsetDate int
	var chatPeer tg.InputPeerClass
	var chatEnt *Entity

	for page := 0; page < 50; page++ {
		res, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetDate: offsetDate,
			OffsetID:   offsetID,
			OffsetPeer: offsetPeer,
			Limit:      pageSize,
		})
		if err != nil {
			return nil, nil, err
		}
		mod, ok := res.AsModified()
		if !ok {
			break
		}
		chats := mod.GetChats()
		users := mod.GetUsers()
		if p, ent, kind, ok := pick(chats, seed.ID, seed.Peer); ok {
			if kind == "channel" {
				return p, ent, nil
			}
			if chatPeer == nil {
				chatPeer, chatEnt = p, ent
			}
			if seed.Peer == PeerChat {
				return chatPeer, chatEnt, nil
			}
		}
		dialogs := mod.GetDialogs()
		_, sliced := res.(*tg.MessagesDialogsSlice)
		if !sliced || len(dialogs) == 0 || len(dialogs) < pageSize {
			break
		}
		next, date, ok := nextOffset(dialogs[len(dialogs)-1], mod.GetMessages(), chats, users)
		if !ok {
			break
		}
		offsetPeer = next
		offsetID = date.id
		offsetDate = date.date
	}
	if chatPeer != nil && seed.Peer != PeerChannel {
		return chatPeer, chatEnt, nil
	}
	return nil, nil, errNotMember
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

func pick(chats []tg.ChatClass, id int64, peer string) (tg.InputPeerClass, *Entity, string, bool) {
	for _, c := range chats {
		ch, ok := c.(*tg.Channel)
		if !ok || ch.ID != id {
			continue
		}
		if peer == PeerChat {
			continue
		}
		return peerChannel(ch), entityChannel(ch), "channel", true
	}
	if peer == PeerChannel {
		return nil, nil, "", false
	}
	for _, c := range chats {
		ch, ok := c.(*tg.Chat)
		if !ok || ch.ID != id {
			continue
		}
		return &tg.InputPeerChat{ChatID: ch.ID}, entityChat(ch), "chat", true
	}
	return nil, nil, "", false
}

func about(ctx context.Context, app *app.Core, api *tg.Client, ent *Entity, peer tg.InputPeerClass) string {
	switch ent.Type {
	case "channel":
		full, err := api.ChannelsGetFullChannel(ctx, &tg.InputChannel{
			ChannelID:  ent.ID,
			AccessHash: accessHash(peer),
		})
		if err != nil {
			app.Log.Warn(fmt.Sprintf("about %d: %v", ent.ID, err))
			return ""
		}
		if f, ok := full.FullChat.(*tg.ChannelFull); ok {
			return f.About
		}
	case "chat":
		full, err := api.MessagesGetFullChat(ctx, ent.ID)
		if err != nil {
			app.Log.Warn(fmt.Sprintf("about %d: %v", ent.ID, err))
			return ""
		}
		if f, ok := full.FullChat.(*tg.ChatFull); ok {
			return f.About
		}
	}
	return ""
}

func entityChannel(ch *tg.Channel) *Entity {
	username, _ := ch.GetUsername()
	display := ch.Title
	if display == "" {
		display = fmt.Sprintf("Channel(%d)", ch.ID)
	}
	return &Entity{ID: ch.ID, Type: "channel", Title: ch.Title, Username: username, Display: display}
}

func entityChat(ch *tg.Chat) *Entity {
	display := ch.Title
	if display == "" {
		display = fmt.Sprintf("Channel(%d)", ch.ID)
	}
	return &Entity{ID: ch.ID, Type: "chat", Title: ch.Title, Display: display}
}

func entityUser(u *tg.User) *Entity {
	username, _ := u.GetUsername()
	first, _ := u.GetFirstName()
	display := fmt.Sprintf("User(%d)", u.ID)
	if username != "" {
		display = "@" + username
	}
	return &Entity{ID: u.ID, Type: "user", Title: first, Username: username, Display: display}
}

func peerChannel(ch *tg.Channel) *tg.InputPeerChannel {
	return &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
}

func peerUser(u *tg.User) *tg.InputPeerUser {
	return &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}
}

func accessHash(peer tg.InputPeerClass) int64 {
	switch p := peer.(type) {
	case *tg.InputPeerChannel:
		return p.AccessHash
	case *tg.InputPeerUser:
		return p.AccessHash
	default:
		return 0
	}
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
		return peerChannel(ch), true
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}, true
	case *tg.PeerUser:
		u := userByID(users, p.UserID)
		if u == nil {
			return nil, false
		}
		return peerUser(u), true
	default:
		return nil, false
	}
}

func fromUpdates(tg.UpdatesClass) (tg.InputPeerClass, *Entity, string) {
	return nil, nil, ""
}

func pause(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
