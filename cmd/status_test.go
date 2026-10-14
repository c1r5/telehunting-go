package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/tgtest/cluster"
	"go.etcd.io/bbolt"
	"go.uber.org/zap"
)

func TestStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	c := cluster.NewCluster(cluster.Options{Logger: zap.NewNop()})
	c.Dispatch(2, "dc")

	user := &tg.User{ID: 10, AccessHash: 10, Self: true}
	user.SetUsername("alice")
	user.SetFirstName("Alice")
	user.SetLastName("Example")
	user.SetPhone("15550000000")

	c.Common().HandleFunc(tg.UsersGetUsersRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.UsersGetUsersRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
		}
		return server.SendVector(req, user)
	})
	c.Common().HandleFunc(tg.HelpGetConfigRequestTypeID, func(server *tgtest.Server, req *tgtest.Request) error {
		var got tg.HelpGetConfigRequest
		if err := got.Decode(req.Buf); err != nil {
			return err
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

	dir := t.TempDir()
	writeBolt(t, filepath.Join(dir, "default"), raw)

	setup := func(_ int, _ string, opts *telegram.Options) {
		opts.PublicKeys = c.Keys()
		opts.Resolver = c.Resolver()
		opts.DCList = c.List()
		opts.Logger = zap.NewNop()
	}

	var stdout, stderr bytes.Buffer
	code := Execute([]string{"auth", "status", "--session", filepath.Join(dir, "default")}, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("código = %d, stderr = %q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q", stderr.String())
	}
	wantText := "Session status: active\nUsername: alice\nUserID: 10\n"
	if stdout.String() != wantText {
		t.Fatalf("stdout = %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Execute([]string{"auth", "status", "--json", "--session", filepath.Join(dir, "default")}, &stdout, &stderr, setup)
	if code != 0 {
		t.Fatalf("código json = %d, stderr = %q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr json = %q", stderr.String())
	}

	want := "{\n  \"id\":         10,\n  \"username\":   \"alice\",\n  \"first_name\": \"Alice\",\n  \"last_name\":  \"Example\",\n  \"phone\":      \"15550000000\",\n  \"bot\":        false\n}\n"
	if stdout.String() != want {
		t.Fatalf("stdout json = %s", stdout.String())
	}

	var got struct {
		ID        int64  `json:"id"`
		Username  string `json:"username"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Phone     string `json:"phone"`
		Bot       bool   `json:"bot"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != user.ID {
		t.Fatalf("id = %d", got.ID)
	}
	username, _ := user.GetUsername()
	if got.Username != username {
		t.Fatalf("username = %q", got.Username)
	}
	first, _ := user.GetFirstName()
	if got.FirstName != first {
		t.Fatalf("first_name = %q", got.FirstName)
	}
	last, _ := user.GetLastName()
	if got.LastName != last {
		t.Fatalf("last_name = %q", got.LastName)
	}
	phone, _ := user.GetPhone()
	if got.Phone != phone {
		t.Fatalf("phone = %q", got.Phone)
	}
	if got.Bot != user.Bot {
		t.Fatalf("bot = %v", got.Bot)
	}
}

func writeBolt(t *testing.T, path string, raw []byte) {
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
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDir() || info.Size() == 0 {
		t.Fatalf("arquivo = dir:%v size:%d", info.IsDir(), info.Size())
	}
}
