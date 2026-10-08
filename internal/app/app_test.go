package app_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/tgtest/cluster"
	coresession "github.com/nxxhx/telehunting-go/core/session"
	"github.com/nxxhx/telehunting-go/internal/app"
	"go.etcd.io/bbolt"
	"go.uber.org/zap"
)

const (
	builtinAppID   = 15055931
	builtinAppHash = "021d433426cbb920eeb95164498fe3d3"
)

func TestOpen(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	dir := t.TempDir()
	body := `{
  "messages": {
    "limit": { "min": 12, "max": 34 },
    "keywords": ["Alpha", "beta"],
    "links_only": false
  }
}
`
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, []byte(body), 0o644); err != nil {
		t.Fatalf("escrever config.json: %v", err)
	}
	gotBody, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("ler config.json: %v", err)
	}
	if string(gotBody) != body {
		t.Fatalf("config.json = %s", gotBody)
	}

	cl := cluster.NewCluster(cluster.Options{Logger: zap.NewNop()})
	cl.Dispatch(2, "dc")

	var flood atomic.Bool
	cl.Common().HandleFunc(tg.UsersGetUsersRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.UsersGetUsersRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		return server.SendVector(req, &tg.User{ID: 10, AccessHash: 10, Self: true})
	})
	cl.Common().HandleFunc(tg.HelpGetConfigRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.HelpGetConfigRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		if flood.Load() {
			return server.SendErr(req, tgerr.New(420, "FLOOD_WAIT_45"))
		}
		return server.SendResult(req, &tg.Config{
			ThisDC:    req.DC,
			DCOptions: cl.List().Options,
		})
	})

	upErr := make(chan error, 1)
	go func() { upErr <- cl.Up(ctx) }()
	select {
	case <-cl.Ready():
	case err := <-upErr:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	mem := &session.StorageMemory{}
	harness := telegram.NewClient(1, "hash", telegram.Options{
		PublicKeys:     cl.Keys(),
		Resolver:       cl.Resolver(),
		DCList:         cl.List(),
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

	boltPath := filepath.Join(dir, "default")
	writeSession(t, boltPath, raw)
	info, err := os.Stat(boltPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDir() || info.Size() == 0 {
		t.Fatalf("arquivo = dir:%v size:%d", info.IsDir(), info.Size())
	}

	var buf bytes.Buffer
	var seenID int
	var seenHash string
	t.Chdir(dir)
	opened, err := app.Open(app.Options{
		Log: &buf,
		Session: coresession.Options{
			Path: boltPath,
			Setup: func(id int, hash string, opts *telegram.Options) {
				seenID = id
				seenHash = hash
				opts.PublicKeys = cl.Keys()
				opts.Resolver = cl.Resolver()
				opts.DCList = cl.List()
				opts.Logger = zap.NewNop()
			},
		},
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if opened.Config.Messages.Limit.Min != 1 {
		t.Fatalf("Messages.Limit.Min = %d", opened.Config.Messages.Limit.Min)
	}
	if opened.Config.Messages.Limit.Max != 34 {
		t.Fatalf("Messages.Limit.Max = %d", opened.Config.Messages.Limit.Max)
	}
	if len(opened.Config.Messages.Keywords) != 2 {
		t.Fatalf("len(Messages.Keywords) = %d", len(opened.Config.Messages.Keywords))
	}
	if opened.Config.Messages.Keywords[0] != "Alpha" {
		t.Fatalf("Messages.Keywords[0] = %q", opened.Config.Messages.Keywords[0])
	}
	if opened.Config.Messages.Keywords[1] != "beta" {
		t.Fatalf("Messages.Keywords[1] = %q", opened.Config.Messages.Keywords[1])
	}
	if opened.Config.Messages.LinksOnly != true {
		t.Fatalf("Messages.LinksOnly = %v", opened.Config.Messages.LinksOnly)
	}

	message := "message"
	_, callerFile, callerLine, ok := runtime.Caller(0)
	opened.Log.Info(message)
	if !ok {
		t.Fatal("caller")
	}
	logLine := buf.String()
	if strings.Count(logLine, "\n") != 1 || !strings.HasSuffix(logLine, "\n") {
		t.Fatalf("log = %q", logLine)
	}
	if strings.Contains(logLine, "\x1b") {
		t.Fatalf("log com ANSI = %q", logLine)
	}
	fields := strings.SplitN(strings.TrimSuffix(logLine, "\n"), " ", 4)
	if len(fields) != 4 {
		t.Fatalf("log = %q", logLine)
	}
	if _, err := time.Parse(time.RFC3339, fields[0]); err != nil {
		t.Fatalf("timestamp = %q", fields[0])
	}
	if fields[1] != "INFO" {
		t.Fatalf("nível = %q", fields[1])
	}
	wantCaller := filepath.Base(callerFile) + ":" + strconv.Itoa(callerLine+1)
	if fields[2] != wantCaller {
		t.Fatalf("caller = %q, want %q", fields[2], wantCaller)
	}
	if fields[3] != "> "+message {
		t.Fatalf("mensagem = %q", fields[3])
	}

	requested := 45 * time.Second
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := opened.Wait(context.Background(), requested)
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		if elapsed != 30*time.Second {
			t.Fatalf("elapsed = %s, want 30s", elapsed)
		}
		if requested != 45*time.Second {
			t.Fatalf("requested = %s, want 45s", requested)
		}
	})

	var fnCalled bool
	var elapsed time.Duration
	err = opened.Run(ctx, func(ctx context.Context, client coresession.Client) error {
		fnCalled = true
		if client == nil {
			t.Fatal("client nil")
		}
		flood.Store(true)
		start := time.Now()
		_, callErr := client.API().HelpGetConfig(ctx)
		elapsed = time.Since(start)
		return callErr
	})
	if seenID != builtinAppID {
		t.Fatalf("app id = %d, want %d", seenID, builtinAppID)
	}
	if seenHash != builtinAppHash {
		t.Fatalf("app hash = %q, want %q", seenHash, builtinAppHash)
	}
	if !fnCalled {
		t.Fatal("fn não rodou")
	}
	wait, ok := tgerr.AsFloodWait(err)
	if !ok {
		t.Fatalf("err = %v", err)
	}
	if wait != 45*time.Second {
		t.Fatalf("flood = %s, want 45s", wait)
	}
	if elapsed < 30*time.Second || elapsed >= 40*time.Second {
		t.Fatalf("elapsed = %s, want 30s", elapsed)
	}
	after, err := os.Stat(boltPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.IsDir() || after.Size() == 0 {
		t.Fatalf("arquivo depois = dir:%v size:%d", after.IsDir(), after.Size())
	}
}

func writeSession(t *testing.T, path string, raw []byte) {
	t.Helper()
	db, err := bbolt.Open(path, 0o600, &bbolt.Options{
		Timeout:      time.Second,
		FreelistType: bbolt.FreelistArrayType,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(tx *bbolt.Tx) error {
		b, err := tx.CreateBucket([]byte("default"))
		if err != nil {
			return err
		}
		return b.Put([]byte("session"), raw)
	})
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
}
