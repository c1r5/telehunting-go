package scan

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/app"
	"github.com/nxxhx/telehunting-go/internal/log"
)

const poolSize = 4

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

type EventKind string

const (
	EntryEvent EventKind = "entry"
	LinkEvent  EventKind = "link"
	DoneEvent  EventKind = "done"
	ErrorEvent EventKind = "error"
)

// Event é um resultado do scan ou o término da execução.
// Kind indica o campo preenchido: Entry, Link, Report ou Err.
type Event struct {
	Kind     EventKind
	Entry    Entry
	Link     Link
	Report   Report
	Err      error
	Canceled bool
}

// eventBus leva os eventos de uma execução até o consumidor.
type eventBus struct {
	events chan Event
}

func newEventBus() *eventBus {
	return &eventBus{events: make(chan Event)}
}

func (b *eventBus) publish(event Event) { b.events <- event }

func (b *eventBus) listen() <-chan Event { return b.events }

func (b *eventBus) close() { close(b.events) }

// Options reúne o contexto, a config, o log e o setup da sessão.
// Context nil usa context.Background(). Log nil descarta os logs.
// Verbose segue para o logger. Falso descarta as linhas e mantém o writer.
// ID vazio gera scan-<unixnano>. NoState não grava scan-state.json.
// LookbackSeconds já preenchido na config permanece, com as palavras-chave dela.
type Options struct {
	Context context.Context
	Config  *config.Config
	Log     io.Writer
	Verbose bool
	Setup   telegram.Setup
	ID      string
	NoState bool
}

type parsed struct {
	seed Seed
	ok   bool
	view Entry
}

// Run publica cada alvo na ordem da onda, os links agregados e um evento terminal.
// O canal é o barramento de eventos. O consumidor lê até ele fechar.
// Sucesso termina com o relatório final. Erro termina com o erro e o relatório parcial.
// Cancelamento marca o evento terminal.
func Run(opt *Options) <-chan Event {
	bus := newEventBus()
	go func() {
		defer bus.close()
		if opt == nil {
			bus.publish(Event{Kind: ErrorEvent, Err: errors.New("scan options nil")})
			return
		}
		ctx := opt.Context
		if ctx == nil {
			ctx = context.Background()
		}
		log := opt.Log
		if log == nil {
			log = io.Discard
		}
		report, err := run(ctx, opt.Config, log, opt.Verbose, opt.Setup, opt.ID, opt.NoState, bus.publish)
		terminal := Event{Report: report, Canceled: ctx.Err() != nil}
		if err != nil {
			terminal.Kind = ErrorEvent
			terminal.Err = err
		} else {
			terminal.Kind = DoneEvent
		}
		bus.publish(terminal)
	}()
	return bus.listen()
}

// run resolve as sementes e os links até o nível pedido.
// cfg já vem montado. RateLimit 0 vira flood de 30s. Cancelar ctx devolve o que já foi resolvido e err nil.
func run(ctx context.Context, cfg *config.Config, log io.Writer, verbose bool, setup telegram.Setup, scanID string, noState bool, emit func(Event)) (Report, error) {
	if cfg == nil {
		return Report{}, fmt.Errorf("config nil")
	}
	flood := cfg.RateLimit
	if flood == 0 {
		flood = 30 * time.Second
	}
	opened, err := app.Open(app.Options{
		Log:     log,
		Verbose: verbose,
		Session: telegram.Options{
			Path:  cfg.Session,
			Flood: flood,
		},
		Setup: setup,
	})
	if err != nil {
		return Report{}, err
	}
	if cfg.LookbackSeconds < 1 {
		return Report{}, &config.FieldError{Field: "lookback_seconds"}
	}
	if cfg.Messages.Keywords == nil {
		cfg.Messages.Keywords = []string{}
	}
	db, err := openDatabase(verbose)
	if err != nil {
		return Report{}, err
	}
	defer db.Close()
	if scanID == "" {
		scanID = fmt.Sprintf("scan-%d", time.Now().UnixNano())
	}
	opened.Config = *cfg
	opened.DB = db
	raw := append([]string(nil), cfg.Seeds...)
	depth := cfg.Depth

	keywords := append([]string(nil), cfg.Messages.Keywords...)
	identity := checkpoint{
		Depth:           depth,
		Seeds:           append([]string(nil), raw...),
		LookbackSeconds: cfg.LookbackSeconds,
		Keywords:        keywords,
	}
	if cfg.Continue && !noState {
		loaded, err := loadCheckpoint()
		if err != nil {
			return Report{}, err
		}
		if !sameRun(loaded, identity) {
			return Report{}, errStateMismatch
		}
		if loaded.Done || (len(loaded.Pending) == 0 && len(loaded.Reading) == 0) {
			report := reportFrom(loaded)
			emitReport(emit, report)
			return report, nil
		}
		st := &stateStore{cp: loaded, scanID: scanID, memory: noState}
		emitEntries(emit, loaded.Entries)
		return runScan(ctx, opened, loaded.resumeItems(), seenMap(loaded), depth, st, emit)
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

	st := &stateStore{cp: identity, scanID: scanID, memory: noState}
	st.cp.Valid = valid
	if err := st.advance(0, items, seen); err != nil {
		return Report{}, err
	}
	report := Report{Depth: depth, Entries: []Entry{}, Links: []Link{}, Valid: valid}
	if valid == 0 {
		for _, item := range items {
			opened.Log.Info(operationLine(item.view, "skipped", 0, 0, false, false))
			report.Entries = append(report.Entries, item.view)
		}
		sortEntries(report.Entries)
		emitEntries(emit, report.Entries)
		if err := st.markDone(); err != nil {
			return report, err
		}
		if err := st.saveReport(report.Entries, nil, []Link{}); err != nil {
			return report, err
		}
		return report, nil
	}
	return runScan(ctx, opened, items, seen, depth, st, emit)
}

func emitEvent(emit func(Event), event Event) {
	if emit != nil {
		emit(event)
	}
}

func emitEntries(emit func(Event), entries []Entry) {
	for _, entry := range entries {
		emitEvent(emit, Event{Kind: EntryEvent, Entry: entry})
	}
}

func emitReport(emit func(Event), report Report) {
	emitEntries(emit, report.Entries)
	for _, link := range report.Links {
		emitEvent(emit, Event{Kind: LinkEvent, Link: link})
	}
}

func runScan(ctx context.Context, app *app.Core, items []parsed, seen map[string]struct{}, depth int, st *stateStore, emit func(Event)) (Report, error) {
	report := Report{Depth: depth, Entries: []Entry{}, Links: []Link{}, Valid: st.cp.Valid}
	var finalizeErr error
	err := app.Run(ctx, func(ctx context.Context) error {
		defer func() {
			entries, texts, reading := st.snapshot()
			report.Entries = entries
			all := append(append([]SourceText{}, texts...), reading...)
			slices.SortStableFunc(all, func(a, b SourceText) int { return cmp.Compare(a.Seq, b.Seq) })
			report.Links = CollectLinks(all)
			if report.Links == nil {
				report.Links = []Link{}
			}
			fillDescriptions(ctx, app, report.Links)
			copyScannedDescriptions(report.Links, report.Entries)
			sortEntries(report.Entries)
			finalizeErr = st.saveReport(report.Entries, texts, report.Links)
			for _, link := range report.Links {
				emitEvent(emit, Event{Kind: LinkEvent, Link: link})
			}
		}()
		return walk(ctx, app, items, seen, depth, st, emit)
	})
	if finalizeErr != nil {
		err = errors.Join(err, finalizeErr)
	}
	if err != nil && ctx.Err() == nil {
		return report, err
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

func walk(ctx context.Context, app *app.Core, items []parsed, seen map[string]struct{}, limit int, st *stateStore, emit func(Event)) error {
	level := st.level()
	current := items
	for {
		if len(current) == 0 {
			return st.markDone()
		}
		app.Log.Info(fmt.Sprintf("onda %d | alvos: %d", level, len(current)))
		batch := runWave(ctx, app, current, st)
		slices.SortFunc(batch, func(a, b scanned) int { return cmp.Compare(a.index, b.index) })
		included := 0
		for _, item := range batch {
			if item.include {
				included++
				emitEvent(emit, Event{Kind: EntryEvent, Entry: item.entry})
			}
		}
		if err := st.takeErr(); err != nil {
			return err
		}
		var next []parsed
		if ctx.Err() == nil && level < limit {
			entries, texts, _ := st.snapshot()
			next = schedule(mentionsAt(entries, texts, level), seen, level+1)
		}
		app.Log.Info(fmt.Sprintf("onda %d | entradas: %d | links novos: %d", level, included, len(next)))
		if ctx.Err() != nil {
			return nil
		}
		if level >= limit || len(next) == 0 {
			return st.markDone()
		}
		level++
		current = next
		if err := st.advance(level, current, seen); err != nil {
			return err
		}
	}
}

func mentionsAt(entries []Entry, texts []SourceText, level int) map[string]*mention {
	at := map[string]struct{}{}
	for _, entry := range entries {
		if entry.Depth == level && entry.Normalized != "" {
			at[entry.Normalized] = struct{}{}
		}
	}
	out := map[string]*mention{}
	for _, src := range texts {
		if _, ok := at[src.Parent]; !ok {
			continue
		}
		noteMentions(src.Text, src.Parent, out)
	}
	return out
}

type waveJob struct {
	index int
	item  parsed
}

func runWave(ctx context.Context, app *app.Core, items []parsed, st *stateStore) []scanned {
	jobs := make(chan waveJob)
	out := make(chan scanned)
	var wg sync.WaitGroup
	n := min(poolSize, len(items))
	for range n {
		wg.Go(func() {
			for job := range jobs {
				got := scanItem(ctx, app, job.item, job.index, st)
				got.index = job.index
				out <- got
			}
		})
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

func scanItem(ctx context.Context, app *app.Core, item parsed, index int, st *stateStore) scanned {
	if app == nil {
		return scanned{}
	}
	if ctx.Err() != nil {
		app.Log.Info(operationLine(item.view, "skipped", 0, 0, false, item.ok))
		return scanned{}
	}
	if !item.ok {
		app.Log.Info(operationLine(item.view, "skipped", 0, 0, false, false))
		_ = st.finish(item.view, nil)
		return scanned{entry: item.view, include: true}
	}
	start := time.Now()
	view, chat, history, err := resolve(ctx, app, item.seed)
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
		since := time.Now().Unix() - app.Config.LookbackSeconds
		n, more, done := readHistory(ctx, app, chat, display, since, historyEntry(st.scanID, view), st.page(view.Normalized), func(cur cursor) {
			_ = st.savePage(view.Normalized, cur)
		})
		if !done {
			return scanned{}
		}
		view.MessagesRead = n
		texts = more
	}
	seq := item.view.Depth*1_000_000 + index
	for i := range texts {
		texts[i].Parent = view.Normalized
		texts[i].Seq = seq
	}
	_ = st.finish(view, texts)
	status := "success"
	if view.Error != "" {
		status = "failed"
	}
	app.Log.Info(operationLine(view, status, len(CollectLinks(texts)), time.Since(start), true, true))
	return scanned{entry: view, texts: texts, include: true}
}

func openDatabase(verbose bool) (*database.DB, error) {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		return nil, &config.FieldError{Field: "database_url"}
	}
	db, err := database.Open(dsn)
	if err != nil {
		return nil, err
	}
	db.Gorm().Logger = log.Gorm(os.Stderr, verbose)
	return db, nil
}

func historyEntry(scanID string, view Entry) model.RawMessage {
	path := []string{view.Normalized}
	if view.From != "" {
		path = []string{view.From, view.Normalized}
	}
	encoded, err := json.Marshal(path)
	if err != nil {
		encoded = []byte(`[]`)
	}
	row := model.RawMessage{
		ScanID:          scanID,
		SeedInput:       view.Input,
		SeedNormalized:  view.Normalized,
		EntryInput:      view.Input,
		EntryNormalized: view.Normalized,
		EntryDepth:      int32(view.Depth),
		EntryFrom:       view.From,
		Path:            model.JSON(encoded),
	}
	if view.Entity != nil {
		row.EntryEntityID = &view.Entity.ID
		row.EntryEntityType = &view.Entity.Type
		row.EntryTitle = &view.Entity.Title
		row.EntryUsername = &view.Entity.Username
	}
	return row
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

func resolve(ctx context.Context, app *app.Core, seed Seed) (Entry, telegram.ChatInfo, bool, error) {
	view := Entry{Input: seed.Input, Normalized: seed.Normalized}
	if app != nil {
		app.Log.Info(fmt.Sprintf("resolvendo %s", seed.Input))
	}
	if seed.Kind == KindID {
		chat, err := app.Telegram.GetChatInfo(ctx, seed.ID, telegram.PeerKind(seed.Peer))
		if err != nil {
			if ctx.Err() != nil {
				return view, telegram.ChatInfo{}, false, ctx.Err()
			}
			if !errors.Is(err, telegram.ErrNotMember) {
				app.Log.Warn(fmt.Sprintf("semente %s: %v", seed.Input, err))
			}
			view.Error = "conta não está no canal"
			return view, telegram.ChatInfo{}, false, nil
		}
		view.Entity = entity(chat)
		view.Joined = true
		if app != nil {
			app.Log.Info(fmt.Sprintf("já participante %s", seed.Input))
		}
		return view, chat, true, nil
	}

	chat, err := app.Telegram.ResolveLink(ctx, telegram.Link{Input: seed.Input, Username: seed.Normalized, Hash: seed.Hash})
	if err != nil {
		if ctx.Err() != nil {
			return view, telegram.ChatInfo{}, false, ctx.Err()
		}
		app.Log.Warn(fmt.Sprintf("semente %s: %v", seed.Input, err))
		view.Error = "resolução falhou"
		return view, telegram.ChatInfo{}, false, nil
	}
	switch chat.Type {
	case telegram.PeerUser:
		view.Entity = entity(chat)
		return view, chat, true, nil
	case telegram.PeerChannel:
		if chat.Username == "" {
			view.Entity = entity(chat)
			view.Error = "canal sem username"
			return view, telegram.ChatInfo{}, false, nil
		}
		if err := app.Telegram.Join(ctx, chat); err != nil {
			if ctx.Err() != nil {
				return view, telegram.ChatInfo{}, false, ctx.Err()
			}
			view.Entity = entity(chat)
			view.Error = "join falhou"
			return view, telegram.ChatInfo{}, false, nil
		}
		chat.Description = app.Telegram.About(ctx, chat)
		view.Entity = entity(chat)
		view.Joined = true
		return view, chat, true, nil
	case telegram.PeerChat:
		view.Entity = entity(chat)
		if chat.Username == "" {
			view.Error = "grupo sem username"
			return view, telegram.ChatInfo{}, false, nil
		}
		view.Error = "grupo sem join por username"
		return view, telegram.ChatInfo{}, false, nil
	default:
		view.Error = "tipo desconhecido"
		return view, telegram.ChatInfo{}, false, nil
	}
}

func entity(chat telegram.ChatInfo) *Entity {
	return &Entity{
		ID:          chat.ID,
		Type:        string(chat.Type),
		Title:       chat.Title,
		Username:    chat.Username,
		Display:     chat.Display,
		Description: chat.Description,
	}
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
