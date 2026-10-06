package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/iyear/tdl/core/middlewares/recovery"
	"github.com/iyear/tdl/core/middlewares/retry"
	"go.etcd.io/bbolt"
)

// Max é o maior tempo que a espera de flood dorme.
const Max = 30 * time.Second

const (
	defaultNamespace = "default"
	sessionKey       = "session"
	appKey           = "app"

	appBuiltin = "builtin"
	appDesktop = "desktop"
)

// Pares publicados em github.com/iyear/tdl/pkg/tclient/app.go.
const (
	builtinAppID   = 15055931
	builtinAppHash = "021d433426cbb920eeb95164498fe3d3"
	desktopAppID   = 2040
	desktopAppHash = "b18441a1ff607e10a989891a5462e627"
)

// Options aponta para o bolt de sessão do tdl.
// O default é o storage bolt documentado: ~/.tdl/data, namespace default.
type Options struct {
	Dir       string
	Namespace string

	// Flood é a primeira espera do retry de FLOOD_WAIT. Zero mantém uma espera única de Max.
	Flood time.Duration

	// Setup recebe o app lido do bolt antes de conectar. O teste aponta o resolver para o cluster.
	Setup func(appID int, appHash string, opts *telegram.Options)
}

// Client é o port que sai da sessão.
type Client interface {
	Self(ctx context.Context) (*tg.User, error)
	API() *tg.Client
}

type gotdClient struct {
	raw *telegram.Client
}

func (g gotdClient) Self(ctx context.Context) (*tg.User, error) {
	return g.raw.Self(ctx)
}

func (g gotdClient) API() *tg.Client {
	return g.raw.API()
}

// Run abre o cliente com a sessão já gravada e chama fn.
// Arquivo, bucket ou chave ausente devolvem erro. Run não cria sessão.
// Setup, quando existe, recebe as opções depois de montadas e antes de telegram.NewClient.
func Run(ctx context.Context, opt Options, fn func(context.Context, Client) error) error {
	if fn == nil {
		return fmt.Errorf("fn nil")
	}

	path, ns, err := opt.file()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("sessão %s: %w", path, err)
	}

	db, err := bbolt.Open(path, 0o600, &bbolt.Options{
		Timeout:      time.Second,
		FreelistType: bbolt.FreelistArrayType,
	})
	if err != nil {
		return fmt.Errorf("abrir sessão: %w", err)
	}
	defer db.Close()

	store := &boltSession{db: db, bucket: []byte(ns)}
	if _, err := store.LoadSession(ctx); err != nil {
		return err
	}
	appID, appHash, err := store.app()
	if err != nil {
		return err
	}

	tgOpts := telegram.Options{
		SessionStorage: store,
		Middlewares: []telegram.Middleware{
			recovery.New(ctx, newBackoff()),
			retry.New(5),
			floodWait{base: opt.Flood},
		},
		ReconnectionBackoff: func() backoff.BackOff { return newBackoff() },
	}
	if opt.Setup != nil {
		opt.Setup(appID, appHash, &tgOpts)
	}

	client := telegram.NewClient(appID, appHash, tgOpts)
	return client.Run(ctx, func(ctx context.Context) error {
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !status.Authorized {
			return fmt.Errorf("sessão não autorizada")
		}
		return fn(ctx, gotdClient{raw: client})
	})
}

func (o Options) file() (path, namespace string, err error) {
	dir := o.Dir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		dir = filepath.Join(home, ".tdl", "data")
	}
	namespace = o.Namespace
	if namespace == "" {
		namespace = defaultNamespace
	}
	return filepath.Join(dir, namespace), namespace, nil
}

func newBackoff() backoff.BackOff {
	b := backoff.NewExponentialBackOff()
	b.Multiplier = 1.1
	b.MaxInterval = 10 * time.Second
	b.MaxElapsedTime = 5 * time.Minute
	return b
}

const (
	floodTries   = 5
	floodCeiling = time.Minute
)

type floodWait struct {
	base time.Duration
}

func (f floodWait) Handle(next tg.Invoker) telegram.InvokeFunc {
	return func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		if f.base <= 0 {
			return waitFloodOnce(ctx, next, input, output)
		}
		gap := f.base
		for try := 0; try < floodTries; try++ {
			err := next.Invoke(ctx, input, output)
			if err == nil {
				return nil
			}
			d, ok := tgerr.AsFloodWait(err)
			if !ok || d <= 0 {
				return err
			}
			if try == floodTries-1 {
				return err
			}
			wait := gap
			if wait > floodCeiling {
				wait = floodCeiling
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			gap *= 2
			if gap > floodCeiling {
				gap = floodCeiling
			}
		}
		return nil
	}
}

func waitFloodOnce(ctx context.Context, next tg.Invoker, input bin.Encoder, output bin.Decoder) error {
	err := next.Invoke(ctx, input, output)
	if err == nil {
		return nil
	}
	d, ok := tgerr.AsFloodWait(err)
	if !ok || d <= 0 {
		return err
	}
	if d > Max {
		d = Max
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return err
	}
}

type boltSession struct {
	db     *bbolt.DB
	bucket []byte
}

func (s *boltSession) app() (int, string, error) {
	raw, ok, err := s.bytes(appKey)
	if err != nil {
		return 0, "", err
	}
	mode := appBuiltin
	if ok {
		mode = string(raw)
	}
	switch mode {
	case appBuiltin:
		return builtinAppID, builtinAppHash, nil
	case appDesktop:
		return desktopAppID, desktopAppHash, nil
	default:
		return 0, "", fmt.Errorf("app %s", mode)
	}
}

func (s *boltSession) LoadSession(context.Context) ([]byte, error) {
	val, ok, err := s.bytes(sessionKey)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("chave %s ausente", sessionKey)
	}
	return val, nil
}

func (s *boltSession) bytes(key string) ([]byte, bool, error) {
	var val []byte
	var found bool
	err := s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket(s.bucket)
		if b == nil {
			return fmt.Errorf("bucket %s ausente", s.bucket)
		}
		v := b.Get([]byte(key))
		if v == nil {
			return nil
		}
		val = append([]byte(nil), v...)
		found = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return val, found, nil
}

func (s *boltSession) StoreSession(_ context.Context, data []byte) error {
	return s.db.Update(func(tx *bbolt.Tx) error {
		b := tx.Bucket(s.bucket)
		if b == nil {
			return fmt.Errorf("bucket %s ausente", s.bucket)
		}
		if b.Get([]byte(sessionKey)) == nil {
			return fmt.Errorf("chave %s ausente", sessionKey)
		}
		return b.Put([]byte(sessionKey), data)
	})
}
