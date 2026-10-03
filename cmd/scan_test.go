package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/tgtest/cluster"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"go.uber.org/zap"
)

func TestScan(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	c := cluster.NewCluster(cluster.Options{Logger: zap.NewNop()})
	c.Dispatch(2, "dc")

	channel := &tg.Channel{
		ID:    4242,
		Title: "Canal A",
		Photo: &tg.ChatPhotoEmpty{},
	}
	channel.SetAccessHash(77)
	channel.SetUsername("canal_a")
	full := &tg.ChannelFull{
		ID:             channel.ID,
		About:          "sobre o canal",
		ChatPhoto:      &tg.PhotoEmpty{},
		NotifySettings: tg.PeerNotifySettings{},
	}

	var joins atomic.Int32
	var dialogs atomic.Int32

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
		if got.Username != "canal_a" {
			t.Errorf("username = %q", got.Username)
		}
		return server.SendResult(req, &tg.ContactsResolvedPeer{
			Peer:  &tg.PeerChannel{ChannelID: channel.ID},
			Chats: []tg.ChatClass{channel},
			Users: []tg.UserClass{},
		})
	})
	c.Common().HandleFunc(tg.ChannelsJoinChannelRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.ChannelsJoinChannelRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		joins.Add(1)
		return server.SendErr(req, tgerr.New(400, "USER_ALREADY_PARTICIPANT"))
	})
	c.Common().HandleFunc(tg.ChannelsGetFullChannelRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.ChannelsGetFullChannelRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		return server.SendResult(req, &tg.MessagesChatFull{
			FullChat: full,
			Chats:    []tg.ChatClass{channel},
			Users:    []tg.UserClass{},
		})
	})
	c.Common().HandleFunc(tg.MessagesGetDialogsRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.MessagesGetDialogsRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		dialogs.Add(1)
		return server.SendResult(req, &tg.MessagesDialogs{
			Dialogs: []tg.DialogClass{
				&tg.Dialog{Peer: &tg.PeerChannel{ChannelID: channel.ID}, TopMessage: 10},
			},
			Messages: []tg.MessageClass{
				&tg.Message{ID: 10, Message: "oi", Date: 1, PeerID: &tg.PeerChannel{ChannelID: channel.ID}},
			},
			Chats: []tg.ChatClass{channel},
			Users: []tg.UserClass{},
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
	if err := os.WriteFile(filepath.Join(work, "config.json"), []byte("{\"messages\":{}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeBolt(t, filepath.Join(work, "default"), raw)
	t.Chdir(work)

	setup := func(_ int, _ string, opts *telegram.Options) {
		opts.PublicKeys = c.Keys()
		opts.Resolver = c.Resolver()
		opts.DCList = c.List()
		opts.Logger = zap.NewNop()
	}

	var stdout, stderr bytes.Buffer
	code := Execute([]string{
		"scan",
		"--dir", work,
		"--namespace", "default",
		"--seed-channel=https://t.me/canal_a",
		"--seed-channel=4242",
		"--seed-channel=999",
	}, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("código = %d, stderr = %q, stdout = %s", code, stderr.String(), stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if joins.Load() != 1 {
		t.Fatalf("joins = %d", joins.Load())
	}
	if dialogs.Load() != 2 {
		t.Fatalf("dialogs = %d", dialogs.Load())
	}

	var got scan.Report
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, stdout.String())
	}
	if len(got.Seeds) != 3 {
		t.Fatalf("seeds = %d", len(got.Seeds))
	}
	if len(got.Links) != 0 {
		t.Fatalf("links = %#v", got.Links)
	}

	url := got.Seeds[0]
	if url.Input != "https://t.me/canal_a" || url.Normalized != "canal_a" || !url.Joined || url.MessagesRead != 0 || url.Error != "" {
		t.Fatalf("url = %+v", url)
	}
	if url.Entity == nil || url.Entity.ID != 4242 || url.Entity.Type != "channel" || url.Entity.Title != "Canal A" || url.Entity.Username != "canal_a" || url.Entity.Display != "Canal A" || url.Entity.Description != "sobre o canal" {
		t.Fatalf("entity url = %+v", url.Entity)
	}

	id := got.Seeds[1]
	if id.Input != "4242" || id.Normalized != "4242" || !id.Joined || id.MessagesRead != 0 || id.Error != "" {
		t.Fatalf("id = %+v", id)
	}
	if id.Entity == nil || id.Entity.ID != 4242 || id.Entity.Type != "channel" || id.Entity.Description != "sobre o canal" {
		t.Fatalf("entity id = %+v", id.Entity)
	}

	missing := got.Seeds[2]
	if missing.Input != "999" || missing.Joined || missing.Entity != nil || missing.Error != "conta não está no canal" || missing.MessagesRead != 0 {
		t.Fatalf("missing = %+v", missing)
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{"scan", "--dir", work, "--namespace", "default"}, &stdout, &stderr, setup)
	if code != 1 {
		t.Fatalf("código sem semente = %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout sem semente = %s", stdout.String())
	}
	if stderr.String() != "nenhuma semente\n" {
		t.Fatalf("stderr sem semente = %q", stderr.String())
	}
}
