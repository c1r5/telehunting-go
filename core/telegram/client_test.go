package telegram

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/session"
	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/tgtest/cluster"
	"github.com/nxxhx/telehunting-go/internal/log"
	"go.etcd.io/bbolt"
	"go.uber.org/zap"
)

func TestWithClient(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	c := cluster.NewCluster(cluster.Options{Logger: zap.NewNop()})
	c.Dispatch(2, "dc")

	var flood atomic.Bool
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
		if flood.Load() {
			return server.SendErr(req, tgerr.New(420, "FLOOD_WAIT_45"))
		}
		return server.SendResult(req, &tg.Config{
			ThisDC:    req.DC,
			DCOptions: c.List().Options,
		})
	})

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
	harness := gotd.NewClient(1, "hash", gotd.Options{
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

	dir := t.TempDir()
	path := filepath.Join(dir, defaultNamespace)
	writeSession(t, path, raw)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDir() || info.Size() == 0 {
		t.Fatalf("arquivo = dir:%v size:%d", info.IsDir(), info.Size())
	}

	var seenID int
	var seenHash string
	var elapsed time.Duration
	var fnCalled bool

	client := NewTelegramClient(log.New(io.Discard), func(id int, hash string, opts *gotd.Options) {
		seenID = id
		seenHash = hash
		opts.PublicKeys = c.Keys()
		opts.Resolver = c.Resolver()
		opts.DCList = c.List()
		opts.Logger = zap.NewNop()
	})
	client.Configure(Options{Path: path})
	err = client.WithClient(ctx, func(ctx context.Context) error {
		fnCalled = true
		api := activeAPI(ctx)
		if api == nil {
			t.Fatal("api nil")
		}
		flood.Store(true)
		start := time.Now()
		_, callErr := api.HelpGetConfig(ctx)
		elapsed = time.Since(start)
		return callErr
	})

	if seenID != builtinAppID {
		t.Fatalf("app id = %d, want %d", seenID, builtinAppID)
	}
	if seenHash != builtinAppHash {
		t.Fatalf("app hash = %q, want %q", seenHash, builtinAppHash)
	}
	gotPath, gotNS, pathErr := (Options{Path: path}).file()
	if pathErr != nil {
		t.Fatal(pathErr)
	}
	if gotNS != defaultNamespace || gotPath != path {
		t.Fatalf("arquivo = %s namespace %s, want %s namespace %s", gotPath, gotNS, path, defaultNamespace)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	defaultPath := filepath.Join(home, ".tdl", "data", defaultNamespace)
	gotDefault, gotDefaultNS, defaultErr := (Options{}).file()
	if defaultErr != nil {
		t.Fatal(defaultErr)
	}
	if gotDefaultNS != defaultNamespace || gotDefault != defaultPath {
		t.Fatalf("default = %s namespace %s, want %s namespace %s", gotDefault, gotDefaultNS, defaultPath, defaultNamespace)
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
	if elapsed < maxFlood || elapsed >= 40*time.Second {
		t.Fatalf("elapsed = %s, want %s", elapsed, maxFlood)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.IsDir() || after.Size() == 0 {
		t.Fatalf("arquivo depois = dir:%v size:%d", after.IsDir(), after.Size())
	}
	stored := readSession(t, path)
	if sessionKeyID(t, stored) != sessionKeyID(t, raw) {
		t.Fatalf("auth key id mudou")
	}

	flood.Store(false)
	if err := os.MkdirAll(filepath.Dir(defaultPath), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSession(t, defaultPath, raw)
	defaultCalled := false
	nestedCalled := false
	var nestedElapsed time.Duration
	client.Configure(Options{})
	err = client.WithClient(ctx, func(ctx context.Context) error {
		defaultCalled = true
		outer := activeAPI(ctx)
		start := time.Now()
		nestedErr := client.WithClient(ctx, func(ctx context.Context) error {
			nestedCalled = true
			if activeAPI(ctx) != outer {
				t.Fatal("api aninhada difere da externa")
			}
			_, err := outer.HelpGetConfig(ctx)
			return err
		})
		nestedElapsed = time.Since(start)
		return nestedErr
	})
	if err != nil || !defaultCalled {
		t.Fatalf("default: %v chamado %v", err, defaultCalled)
	}
	if !nestedCalled {
		t.Fatal("fn aninhado não rodou")
	}
	if nestedElapsed >= time.Second {
		t.Fatalf("aninhado = %s, esperou o lock do bolt", nestedElapsed)
	}
}

func activeAPI(ctx context.Context) *tg.Client {
	cur, _ := ctx.Value(activeKey{}).(active)
	return cur.api
}

func sessionKeyID(t *testing.T, raw []byte) string {
	t.Helper()
	var v struct {
		Data struct {
			AuthKeyID []byte
		}
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Data.AuthKeyID) == 0 {
		t.Fatal("auth key id vazio")
	}
	return hex.EncodeToString(v.Data.AuthKeyID)
}

func readSession(t *testing.T, path string) []byte {
	t.Helper()
	db, err := bbolt.Open(path, 0o600, &bbolt.Options{
		Timeout:      time.Second,
		FreelistType: bbolt.FreelistArrayType,
	})
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	err = db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket([]byte(defaultNamespace))
		if b == nil {
			t.Fatal("bucket ausente")
		}
		v := b.Get([]byte(sessionKey))
		if v == nil {
			t.Fatal("chave ausente")
		}
		raw = append([]byte(nil), v...)
		return nil
	})
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
	return raw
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
		b, err := tx.CreateBucket([]byte(defaultNamespace))
		if err != nil {
			return err
		}
		return b.Put([]byte(sessionKey), raw)
	})
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
}
