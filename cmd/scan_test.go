package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/tgtest/cluster"
	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"
	coretelegram "github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/nxxhx/telehunting-go/pkgs/log"
	"github.com/nxxhx/telehunting-go/pkgs/module"
	"go.uber.org/zap"
)

func TestScan(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	c := cluster.NewCluster(cluster.Options{Logger: zap.NewNop()})
	c.Dispatch(2, "dc")

	channelA := testChannel(4242, 77, "Canal A", "canal_a")
	channelB := testChannel(4343, 78, "Canal B", "canal_b")
	channelOutro := testChannel(5151, 79, "Outro", "outro")
	channelNeto := testChannel(6161, 80, "Neto", "neto")

	var joins atomic.Int32
	var joinsA atomic.Int32
	var floodBudget atomic.Int32
	var flight atomic.Int32
	var maxFlight atomic.Int32
	secondJoin := make(chan struct{})
	var onceSecond sync.Once
	coretelegram.JoinObserver = func() func() {
		n := flight.Add(1)
		for {
			old := maxFlight.Load()
			if n <= old || maxFlight.CompareAndSwap(old, n) {
				break
			}
		}
		if n >= 2 {
			onceSecond.Do(func() { close(secondJoin) })
		}
		select {
		case <-secondJoin:
		case <-time.After(15 * time.Second):
		}
		return func() { flight.Add(-1) }
	}
	t.Cleanup(func() { coretelegram.JoinObserver = nil })
	var blockB atomic.Bool
	var once sync.Once
	bStarted := make(chan struct{})
	release := make(chan struct{})
	scan.BeforeHistory = func(id int64) {
		if id == channelB.ID && blockB.Load() {
			once.Do(func() { close(bStarted) })
			<-release
		}
	}
	t.Cleanup(func() { scan.BeforeHistory = nil })

	c.Common().HandleFunc(tg.UsersGetUsersRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.UsersGetUsersRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		return server.SendVector(req, &tg.User{ID: 10, AccessHash: 10, Self: true})
	})
	c.Common().HandleFunc(tg.HelpGetConfigRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.HelpGetConfigRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		return server.SendResult(req, &tg.Config{ThisDC: req.DC, DCOptions: c.List().Options})
	})
	c.Common().HandleFunc(tg.ContactsResolveUsernameRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.ContactsResolveUsernameRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		var ch *tg.Channel
		switch got.Username {
		case "canal_a":
			ch = channelA
		case "canal_b":
			ch = channelB
		case "outro":
			ch = channelOutro
		case "neto":
			ch = channelNeto
		case "sumiu":
			return server.SendErr(req, tgerr.New(400, "USERNAME_NOT_OCCUPIED"))
		default:
			return server.SendErr(req, tgerr.New(400, "USERNAME_NOT_OCCUPIED"))
		}
		return server.SendResult(req, &tg.ContactsResolvedPeer{
			Peer:  &tg.PeerChannel{ChannelID: ch.ID},
			Chats: []tg.ChatClass{ch},
			Users: []tg.UserClass{},
		})
	})
	c.Common().HandleFunc(tg.ChannelsJoinChannelRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.ChannelsJoinChannelRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		if ch, ok := got.Channel.(*tg.InputChannel); ok && ch.ChannelID == channelA.ID {
			joinsA.Add(1)
		}
		joins.Add(1)
		return server.SendErr(req, tgerr.New(400, "USER_ALREADY_PARTICIPANT"))
	})
	c.Common().HandleFunc(tg.ChannelsGetFullChannelRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.ChannelsGetFullChannelRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		about := "sobre o canal"
		id := channelA.ID
		if ch, ok := got.Channel.(*tg.InputChannel); ok {
			id = ch.ChannelID
			switch ch.ChannelID {
			case channelB.ID:
				about = "sobre o canal b"
			case channelOutro.ID:
				about = "sobre o outro"
			case channelNeto.ID:
				about = "sobre o neto"
			}
		}
		return server.SendResult(req, &tg.MessagesChatFull{
			FullChat: &tg.ChannelFull{
				ID:             id,
				About:          about,
				ChatPhoto:      &tg.PhotoEmpty{},
				NotifySettings: tg.PeerNotifySettings{},
			},
			Chats: []tg.ChatClass{channelA, channelB, channelOutro, channelNeto},
			Users: []tg.UserClass{},
		})
	})
	c.Common().HandleFunc(tg.MessagesGetHistoryRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.MessagesGetHistoryRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		id := int64(0)
		if ch, ok := got.Peer.(*tg.InputPeerChannel); ok {
			id = ch.ChannelID
		}
		if id == channelA.ID {
			for {
				left := floodBudget.Load()
				if left <= 0 {
					break
				}
				if floodBudget.CompareAndSwap(left, left-1) {
					return server.SendErr(req, tgerr.New(420, "FLOOD_WAIT_45"))
				}
			}
		}
		peer := &tg.PeerChannel{ChannelID: id}
		var msgs []tg.MessageClass
		switch id {
		case channelA.ID:
			doc := historyMessage(40, "arquivo", peer)
			doc.Media = &tg.MessageMediaDocument{Document: &tg.Document{ID: 9, MimeType: "text/plain"}}
			old := historyMessage(1, "alpha https://t.me/antigo", peer)
			old.Date = 1
			msgs = []tg.MessageClass{
				doc,
				historyMessage(30, "alpha https://t.me/outro", peer),
				historyMessage(20, "beta https://t.me/some", peer),
				historyMessage(10, "alpha https://t.me/outro e https://t.me/joinchat/HASH", peer),
				old,
			}
		case channelB.ID:
			msgs = []tg.MessageClass{
				historyMessage(5, "alpha https://t.me/outro", peer),
			}
		case channelOutro.ID:
			msgs = []tg.MessageClass{
				historyMessage(4, "alpha https://t.me/neto", peer),
			}
		default:
			msgs = []tg.MessageClass{}
		}
		return server.SendResult(req, &tg.MessagesMessages{
			Messages: msgs,
			Chats:    []tg.ChatClass{},
			Users:    []tg.UserClass{},
		})
	})
	c.Common().Fallback(tgtest.HandlerFunc(func(server *tgtest.Server, req *tgtest.Request) error {
		id, err := req.Buf.PeekID()
		if err != nil {
			return err
		}
		return server.SendErr(req, tgerr.New(400, fmt.Sprintf("UNHANDLED_%08x", id)))
	}))

	upErr := make(chan error, 1)
	go func() { upErr <- c.Up(ctx) }()
	select {
	case <-c.Ready():
	case err := <-upErr:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	mem := &session.StorageMemory{}
	harness := telegram.NewClient(1, "hash", telegram.Options{
		PublicKeys:     c.Keys(),
		Resolver:       c.Resolver(),
		DCList:         c.List(),
		SessionStorage: mem,
		Logger:         zap.NewNop(),
	})
	if err := harness.Run(ctx, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	raw, err := mem.LoadSession(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 {
		t.Fatal("sessão do harness vazia")
	}

	work := t.TempDir()
	t.Setenv("DATABASE_URL", cmdDSN)
	prepareCmdDB(t)
	setScanKeywords(t, []string{"alpha"})
	writeBolt(t, filepath.Join(work, "default"), raw)
	t.Chdir(work)

	setup := func(_ int, _ string, opts *telegram.Options) {
		opts.PublicKeys = c.Keys()
		opts.Resolver = c.Resolver()
		opts.DCList = c.List()
		opts.Logger = zap.NewNop()
	}
	usageArgs := []struct {
		args   []string
		stderr string
	}{
		{[]string{"scan", "--session", filepath.Join(work, "default"), "--seed-channel=https://t.me/canal_a"}, "depth\n"},
		{[]string{"scan", "--session", filepath.Join(work, "default"), "--depth", "0", "--seed-channel=https://t.me/canal_a"}, "depth\n"},
		{[]string{"scan", "--session", filepath.Join(work, "default"), "--depth", "-1", "--seed-channel=https://t.me/canal_a"}, "depth\n"},
		{[]string{"scan", "--session", filepath.Join(work, "default"), "--depth", "1", "--seed-channel=https://t.me/canal_a", "--rate-limit=9"}, "rate_limit\n"},
		{[]string{"scan", "--session", filepath.Join(work, "default"), "--depth", "1", "--seed-channel=https://t.me/canal_a", "--rate-limit=61s"}, "rate_limit\n"},
		{[]string{"scan", "--session", filepath.Join(work, "default"), "--depth", "1", "--seed-channel=https://t.me/canal_a", "--rate-limit=1m"}, "rate_limit\n"},
	}
	for _, item := range usageArgs {
		var stdout, stderr bytes.Buffer
		code := Execute(item.args, &stdout, &stderr, setup)
		if code != 1 || stdout.Len() != 0 || stderr.String() != item.stderr {
			t.Fatalf("uso %#v código = %d, stderr = %q, stdout = %s", item.args, code, stderr.String(), stdout.String())
		}
	}

	args := []string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "1",
		"--seed-channel=https://t.me/canal_a",
		"--seed-channel=https://t.me/canal_b",
		"--seed-channel=https://t.me/sumiu",
	}

	var stdout, stderr bytes.Buffer
	code := Execute(args, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}
	if strings.Contains(stderr.String(), "scan | depth") {
		t.Fatalf("stderr com log: %q", stderr.String())
	}
	if joins.Load() != 3 {
		t.Fatalf("joins = %d", joins.Load())
	}
	if maxFlight.Load() < 2 {
		t.Fatalf("joins em voo = %d", maxFlight.Load())
	}

	var got scan.Report
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, stdout.String())
	}
	if got.Depth != 1 {
		t.Fatalf("depth = %d", got.Depth)
	}
	wantOrder := []string{"canal_a", "canal_b", "sumiu", "https://t.me/joinchat/HASH", "outro"}
	if len(got.Entries) != len(wantOrder) {
		t.Fatalf("entries = %+v", got.Entries)
	}
	for i, norm := range wantOrder {
		if got.Entries[i].Normalized != norm {
			t.Fatalf("ordem[%d] = %s", i, got.Entries[i].Normalized)
		}
	}

	a := got.Entries[0]
	if a.Input != "https://t.me/canal_a" || a.Depth != 0 || a.From != "" || !a.Joined || a.MessagesRead != 2 || a.Error != "" {
		t.Fatalf("canal a = %+v", a)
	}
	assertStoredMessages(t)
	if a.Entity == nil || a.Entity.ID != 4242 || a.Entity.Display != "Canal A" || a.Entity.Description != "sobre o canal" {
		t.Fatalf("entity a = %+v", a.Entity)
	}

	b := got.Entries[1]
	if b.Input != "https://t.me/canal_b" || b.Depth != 0 || b.From != "" || !b.Joined || b.MessagesRead != 1 || b.Error != "" {
		t.Fatalf("canal b = %+v", b)
	}
	if b.Entity == nil || b.Entity.Display != "Canal B" || b.Entity.Description != "sobre o canal b" {
		t.Fatalf("entity b = %+v", b.Entity)
	}

	miss := got.Entries[2]
	if miss.Input != "https://t.me/sumiu" || miss.Depth != 0 || miss.Joined || miss.Entity != nil || miss.Error != "resolução falhou" {
		t.Fatalf("sumiu = %+v", miss)
	}

	inviteEntry := got.Entries[3]
	if inviteEntry.Input != "https://t.me/joinchat/HASH" || inviteEntry.Depth != 1 || inviteEntry.From != "canal_a" || inviteEntry.Joined || inviteEntry.Error != "resolução falhou" {
		t.Fatalf("joinchat entry = %+v", inviteEntry)
	}
	followed := got.Entries[4]
	if followed.Input != "https://t.me/outro" || followed.Depth != 1 || followed.From != "canal_a" || !followed.Joined || followed.MessagesRead != 1 || followed.Error != "" {
		t.Fatalf("outro entry = %+v", followed)
	}
	if followed.Entity == nil || followed.Entity.Display != "Outro" || followed.Entity.Description != "sobre o outro" {
		t.Fatalf("entity outro = %+v", followed.Entity)
	}
	for _, entry := range got.Entries {
		if entry.Normalized == "neto" {
			t.Fatalf("neto virou entrada")
		}
	}

	if len(got.Links) != 3 {
		t.Fatalf("links = %#v", got.Links)
	}
	outro := got.Links[0]
	if outro.Normalized != "outro" || outro.URL != "https://t.me/outro" || outro.Kind != "username" || outro.Mentions != 3 || outro.Description != "sobre o outro" {
		t.Fatalf("outro = %+v", outro)
	}
	if len(outro.Sources) != 2 || outro.Sources[0] != "Canal A" || outro.Sources[1] != "Canal B" {
		t.Fatalf("sources = %#v", outro.Sources)
	}
	invite := got.Links[1]
	if invite.Normalized != "https://t.me/joinchat/HASH" || invite.Kind != "joinchat" || invite.Mentions != 1 || invite.Description != "" {
		t.Fatalf("joinchat = %+v", invite)
	}
	if len(invite.Sources) != 1 || invite.Sources[0] != "Canal A" {
		t.Fatalf("joinchat sources = %#v", invite.Sources)
	}
	neto := got.Links[2]
	if neto.Normalized != "neto" || neto.Mentions != 1 || neto.Description != "sobre o neto" {
		t.Fatalf("neto = %+v", neto)
	}
	for _, link := range got.Links {
		if link.Normalized == "some" {
			t.Fatalf("some entrou em links")
		}
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "2",
		"--seed-channel=https://t.me/canal_a",
		"--seed-channel=https://t.me/canal_b",
		"--seed-channel=https://t.me/sumiu",
	}, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("depth 2 código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}
	var deep scan.Report
	if err := json.Unmarshal(stdout.Bytes(), &deep); err != nil {
		t.Fatalf("depth 2 json: %v\n%s", err, stdout.String())
	}
	if deep.Depth != 2 {
		t.Fatalf("depth = %d", deep.Depth)
	}
	var outroEntry, netoEntry *scan.Entry
	for i := range deep.Entries {
		switch deep.Entries[i].Normalized {
		case "outro":
			outroEntry = &deep.Entries[i]
		case "neto":
			netoEntry = &deep.Entries[i]
		}
	}
	if outroEntry == nil || outroEntry.Depth != 1 || outroEntry.From != "canal_a" {
		t.Fatalf("outro = %+v", outroEntry)
	}
	if netoEntry == nil || netoEntry.Input != "https://t.me/neto" || netoEntry.Depth != 2 || netoEntry.From != "outro" || !netoEntry.Joined {
		t.Fatalf("neto entry = %+v", netoEntry)
	}
	if netoEntry.Entity == nil || netoEntry.Entity.Description != "sobre o neto" {
		t.Fatalf("neto entity = %+v", netoEntry.Entity)
	}
	for _, link := range deep.Links {
		if link.Normalized == "neto" && link.Description != "sobre o neto" {
			t.Fatalf("neto link = %+v", link)
		}
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{"scan", "--session", filepath.Join(work, "default")}, &stdout, &stderr, setup)
	if code != 1 {
		t.Fatalf("código sem semente = %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout sem semente = %s", stdout.String())
	}
	if stderr.String() != "depth\n" {
		t.Fatalf("stderr sem semente = %q", stderr.String())
	}

	setScanKeywords(t, []string{"beta", "gamma", "extra"})
	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "1",
		"--seed-channel=https://t.me/canal_a",
	}, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("flags código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}
	var flagged scan.Report
	if err := json.Unmarshal(stdout.Bytes(), &flagged); err != nil {
		t.Fatalf("flags json: %v\n%s", err, stdout.String())
	}
	if flagged.Depth != 1 || len(flagged.Entries) != 2 {
		t.Fatalf("flags entries = %+v", flagged.Entries)
	}
	flagA := flagged.Entries[0]
	if flagA.Normalized != "canal_a" || flagA.Depth != 0 || flagA.MessagesRead != 1 || flagA.Error != "" || !flagA.Joined {
		t.Fatalf("flags canal a = %+v", flagA)
	}
	flagSome := flagged.Entries[1]
	if flagSome.Input != "https://t.me/some" || flagSome.Normalized != "some" || flagSome.Depth != 1 || flagSome.From != "canal_a" || flagSome.Joined || flagSome.Error != "resolução falhou" {
		t.Fatalf("flags some = %+v", flagSome)
	}
	if len(flagged.Links) != 1 || flagged.Links[0].Normalized != "some" || flagged.Links[0].URL != "https://t.me/some" || flagged.Links[0].Mentions != 1 {
		t.Fatalf("flags links = %#v", flagged.Links)
	}
	for _, entry := range flagged.Entries {
		if entry.Normalized == "outro" || entry.Normalized == "https://t.me/joinchat/HASH" {
			t.Fatalf("flags seguiu %s", entry.Normalized)
		}
	}

	blockB.Store(true)
	runCtx, runCancel := context.WithCancel(context.Background())
	var partial scan.Report
	var runErr error
	var streamEntries []scan.Entry
	var streamTerminal scan.Event
	done := make(chan struct{})
	setScanKeywords(t, []string{"alpha"})
	go func() {
		file := &config.Config{}
		file.Session = filepath.Join(work, "default")
		file.Depth = 1
		file.Seeds = []string{
			"https://t.me/canal_a",
			"https://t.me/canal_b",
			"https://t.me/sumiu",
		}
		ready, fileErr := config.NewConfig(file)
		if fileErr != nil {
			runErr = fileErr
			close(done)
			return
		}
		if fileErr = scanWindow(ready); fileErr != nil {
			runErr = fileErr
			close(done)
			return
		}
		for event := range newScanService(setup).Scan(runCtx, scan.Request{Config: ready}) {
			switch event.Kind {
			case scan.ResolvedEvent:
			case scan.EntryEvent:
				streamEntries = append(streamEntries, event.Entry)
			case scan.LinkEvent:
			case scan.DoneEvent:
				partial = event.Report
				streamTerminal = event
			case scan.ErrorEvent:
				partial = event.Report
				runErr = event.Err
				streamTerminal = event
			default:
				runErr = fmt.Errorf("tipo de evento de scan inválido: %q", event.Kind)
			}
		}
		close(done)
	}()
	select {
	case <-bStarted:
	case <-time.After(30 * time.Second):
		t.Fatal("segunda semente não começou")
	}
	time.Sleep(500 * time.Millisecond)
	runCancel()
	close(release)
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("scan cancelado não encerrou")
	}
	if runErr != nil {
		t.Fatalf("cancel: %v", runErr)
	}
	if streamTerminal.Kind != scan.DoneEvent || !streamTerminal.Canceled {
		t.Fatalf("término do stream cancelado = %+v", streamTerminal)
	}
	if len(partial.Entries) < 1 || partial.Entries[0].Input != "https://t.me/canal_a" || partial.Entries[0].MessagesRead != 2 {
		t.Fatalf("parcial entries = %+v", partial.Entries)
	}
	if len(streamEntries) != len(partial.Entries) ||
		len(streamEntries) < 1 || streamEntries[0].Normalized != "canal_a" {
		t.Fatalf("entradas parciais do stream = %+v", streamEntries)
	}
	found := false
	for _, link := range partial.Links {
		if link.Normalized == "outro" && link.Mentions == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("parcial links = %#v", partial.Links)
	}

	var disk struct {
		Done    bool         `json:"done"`
		Entries []scan.Entry `json:"entries"`
		Pending []struct {
			Normalized string `json:"normalized"`
		} `json:"pending"`
	}
	saved, err := os.ReadFile("scan-state.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(saved, &disk); err != nil {
		t.Fatal(err)
	}
	if disk.Done {
		t.Fatal("estado concluído")
	}
	sawA := false
	for _, entry := range disk.Entries {
		if entry.Normalized == "canal_a" && entry.MessagesRead == 2 {
			sawA = true
		}
	}
	if !sawA {
		t.Fatalf("estado entries = %+v", disk.Entries)
	}
	sawB := false
	for _, job := range disk.Pending {
		if job.Normalized == "canal_b" {
			sawB = true
		}
	}
	if !sawB {
		t.Fatalf("estado pending = %+v", disk.Pending)
	}

	blockB.Store(false)
	cont := []string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "1",
		"--continue",
		"--seed-channel=https://t.me/canal_a",
		"--seed-channel=https://t.me/canal_b",
		"--seed-channel=https://t.me/sumiu",
	}
	joinedA := joinsA.Load()
	stdout.Reset()
	stderr.Reset()
	code = Execute(cont, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("continue código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}
	if joinsA.Load() != joinedA {
		t.Fatalf("continue refez canal_a: %d -> %d", joinedA, joinsA.Load())
	}
	var resumed scan.Report
	if err := json.Unmarshal(stdout.Bytes(), &resumed); err != nil {
		t.Fatalf("continue json: %v\n%s", err, stdout.String())
	}
	resumedOrder := []string{"canal_a", "canal_b", "sumiu", "https://t.me/joinchat/HASH", "outro"}
	if len(resumed.Entries) != len(resumedOrder) {
		t.Fatalf("continue entries = %+v", resumed.Entries)
	}
	for i, norm := range resumedOrder {
		if resumed.Entries[i].Normalized != norm {
			t.Fatalf("continue ordem[%d] = %s", i, resumed.Entries[i].Normalized)
		}
	}
	if resumed.Entries[0].MessagesRead != 2 || resumed.Entries[1].MessagesRead != 1 {
		t.Fatalf("continue leitura = %+v", resumed.Entries[:2])
	}

	joined := joins.Load()
	stdout.Reset()
	stderr.Reset()
	code = Execute(cont, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("continue de novo código = %d, stderr = %q", code, stderr.String())
	}
	if joins.Load() != joined {
		t.Fatalf("continue de novo joins %d -> %d", joined, joins.Load())
	}

	joinedA = joinsA.Load()
	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "1",
		"--seed-channel=https://t.me/canal_a",
		"--seed-channel=https://t.me/canal_b",
		"--seed-channel=https://t.me/sumiu",
	}, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("do zero código = %d, stderr = %q", code, stderr.String())
	}
	if joinsA.Load() <= joinedA {
		t.Fatalf("do zero joins canal_a = %d, antes %d", joinsA.Load(), joinedA)
	}

	if err := os.Remove("scan-state.json"); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Execute(cont, &stdout, &stderr, setup)
	if code != 1 || stdout.Len() != 0 || !bytes.Contains(stderr.Bytes(), []byte("estado ausente\n")) {
		t.Fatalf("ausente código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}

	if err := os.WriteFile("scan-state.json", []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Execute(cont, &stdout, &stderr, setup)
	if code != 1 || stdout.Len() != 0 || !bytes.Contains(stderr.Bytes(), []byte("estado inválido\n")) {
		t.Fatalf("inválido código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "1",
		"--seed-channel=https://t.me/canal_a",
		"--seed-channel=https://t.me/canal_b",
		"--seed-channel=https://t.me/sumiu",
	}, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("regrava código = %d, stderr = %q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "2",
		"--continue",
		"--seed-channel=https://t.me/canal_a",
		"--seed-channel=https://t.me/canal_b",
		"--seed-channel=https://t.me/sumiu",
	}, &stdout, &stderr, setup)
	if code != 1 || stdout.Len() != 0 || !bytes.Contains(stderr.Bytes(), []byte("estado incompatível\n")) {
		t.Fatalf("incompatível código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}

	floodBudget.Store(1)
	stdout.Reset()
	stderr.Reset()
	started := time.Now()
	code = Execute([]string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "1",
		"--seed-channel=https://t.me/canal_a",
	}, &stdout, &stderr, setup)
	elapsed := time.Since(started)
	if code != 0 {
		t.Fatalf("flood 30s código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}
	if elapsed < 30*time.Second || elapsed >= 45*time.Second {
		t.Fatalf("flood 30s elapsed = %s", elapsed)
	}
	var onceFlood scan.Report
	if err := json.Unmarshal(stdout.Bytes(), &onceFlood); err != nil {
		t.Fatalf("flood 30s json: %v\n%s", err, stdout.String())
	}
	if len(onceFlood.Entries) < 1 || onceFlood.Entries[0].Normalized != "canal_a" || onceFlood.Entries[0].MessagesRead != 2 {
		t.Fatalf("flood 30s entries = %+v", onceFlood.Entries)
	}
	if floodBudget.Load() != 0 {
		t.Fatalf("flood 30s sobrou %d", floodBudget.Load())
	}

	floodBudget.Store(2)
	stdout.Reset()
	stderr.Reset()
	started = time.Now()
	code = Execute([]string{
		"scan",
		"--session", filepath.Join(work, "default"),
		"--depth", "1",
		"--rate-limit=40s",
		"--seed-channel=https://t.me/canal_a",
	}, &stdout, &stderr, setup)
	elapsed = time.Since(started)
	if code != 0 {
		t.Fatalf("flood 40s código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}
	if elapsed < 100*time.Second || elapsed >= 115*time.Second {
		t.Fatalf("flood 40s elapsed = %s", elapsed)
	}
	var capped scan.Report
	if err := json.Unmarshal(stdout.Bytes(), &capped); err != nil {
		t.Fatalf("flood 40s json: %v\n%s", err, stdout.String())
	}
	if len(capped.Entries) < 1 || capped.Entries[0].Normalized != "canal_a" || capped.Entries[0].MessagesRead != 2 {
		t.Fatalf("flood 40s entries = %+v", capped.Entries)
	}
	if floodBudget.Load() != 0 {
		t.Fatalf("flood 40s sobrou %d", floodBudget.Load())
	}

	eventConfig, err := config.NewConfig(&config.Config{
		Continue: true,
		Depth:    1,
		Seeds:    []string{"https://t.me/canal_a"},
		Session:  filepath.Join(work, "default"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := scanWindow(eventConfig); err != nil {
		t.Fatal(err)
	}
	var streamedEntries []scan.Entry
	var streamedLinks []scan.Link
	var final scan.Event
	terminalSeen := false
	sawLink := false
	for event := range newScanService(setup).Scan(ctx, scan.Request{Config: eventConfig}) {
		if terminalSeen {
			t.Fatalf("event after terminal event: %+v", event)
		}
		switch event.Kind {
		case scan.ResolvedEvent:
		case scan.EntryEvent:
			if sawLink {
				t.Fatalf("entry after aggregated links: %+v", event.Entry)
			}
			streamedEntries = append(streamedEntries, event.Entry)
		case scan.LinkEvent:
			sawLink = true
			streamedLinks = append(streamedLinks, event.Link)
		case scan.DoneEvent, scan.ErrorEvent:
			terminalSeen = true
			final = event
		default:
			t.Fatalf("unknown event kind: %q", event.Kind)
		}
	}
	if !terminalSeen || final.Kind != scan.DoneEvent || final.Canceled || final.Err != nil {
		t.Fatalf("terminal event = %+v", final)
	}
	if len(streamedEntries) != len(final.Report.Entries) || len(streamedLinks) != len(final.Report.Links) {
		t.Fatalf("streamed entries/links = %d/%d, report = %d/%d",
			len(streamedEntries), len(streamedLinks), len(final.Report.Entries), len(final.Report.Links))
	}
	for i := range final.Report.Entries {
		if streamedEntries[i] != final.Report.Entries[i] {
			t.Fatalf("streamed entry[%d] = %+v, report = %+v", i, streamedEntries[i], final.Report.Entries[i])
		}
	}
	for i := range final.Report.Links {
		if streamedLinks[i].Normalized != final.Report.Links[i].Normalized {
			t.Fatalf("streamed link[%d] = %+v, report = %+v", i, streamedLinks[i], final.Report.Links[i])
		}
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute(append([]string{"-v"}, args...), &stdout, &stderr, setup)
	if code != 0 || !strings.Contains(stderr.String(), "scan | depth") {
		t.Fatalf("verbose código = %d, stderr = %q", code, stderr.String())
	}
}

func testChannel(id, hash int64, title, username string) *tg.Channel {
	ch := &tg.Channel{
		ID:    id,
		Title: title,
		Photo: &tg.ChatPhotoEmpty{},
	}
	ch.SetAccessHash(hash)
	ch.SetUsername(username)
	return ch
}

func historyMessage(id int, text string, peer tg.PeerClass) *tg.Message {
	return &tg.Message{ID: id, Message: text, Date: int(time.Now().Unix()), PeerID: peer}
}

func assertStoredMessages(t *testing.T) {
	t.Helper()
	db, err := database.Open(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var rows []model.RawMessage
	if err := db.Gorm().Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	var sawLink, sawPlain, sawFile, sawOld bool
	for _, row := range rows {
		text := ""
		if row.Text != nil {
			text = *row.Text
		}
		switch text {
		case "beta https://t.me/some":
			sawLink = true
			if row.HasAttachment {
				t.Fatalf("link com anexo %#v", row)
			}
		case "arquivo":
			sawPlain = true
			sawFile = row.HasAttachment
			if row.MediaConstructor == nil || *row.MediaConstructor == "" {
				t.Fatalf("arquivo sem media %#v", row)
			}
		case "alpha https://t.me/antigo":
			sawOld = true
		}
		if text == "alpha https://t.me/outro" && row.HasAttachment {
			t.Fatalf("outro com anexo")
		}
	}
	if !sawLink || !sawPlain || !sawFile || sawOld {
		t.Fatalf("linhas link=%v texto=%v arquivo=%v antiga=%v total=%d", sawLink, sawPlain, sawFile, sawOld, len(rows))
	}
}

func setScanKeywords(t *testing.T, words []string) {
	t.Helper()
	db, err := database.Open(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	raw, err := json.Marshal(words)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Model(&model.MonitorConfig{}).Where("id = ?", 1).Update("keywords", model.JSON(raw)).Error; err != nil {
		t.Fatal(err)
	}
}

func newScanService(setup coretelegram.Setup) *scan.Service {
	logger := log.New(io.Discard)
	client := coretelegram.NewTelegramClient(logger, setup)
	return scan.NewModule(module.ModuleOptions{
		Client:   client,
		Telegram: coretelegram.NewService(client, logger),
		Database: database.NewProvider(logger),
		Logger:   logger,
	}).Service()
}

func scanWindow(cfg *config.Config) error {
	db, err := database.NewProvider(log.New(io.Discard)).DB()
	if err != nil {
		return err
	}
	row, words, err := database.ReadMonitorConfig(db)
	if err != nil {
		return err
	}
	cfg.LookbackSeconds = row.LookbackSeconds
	cfg.Messages.Keywords = append([]string(nil), words...)
	return nil
}
