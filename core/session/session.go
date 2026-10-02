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
)

// Options aponta para o bolt de sessão do tdl.
type Options struct {
	AppID     int
	AppHash   string
	Dir       string
	Namespace string

	// setup recebe o cliente antes de conectar. O teste aponta o resolver para o cluster.
	setup func(appID int, appHash string, opts *telegram.Options)
}

// Run abre o cliente com a sessão já gravada e chama fn.
// Arquivo, bucket ou chave ausente devolvem erro. Run não cria sessão.
func Run(ctx context.Context, opt Options, fn func(context.Context, *telegram.Client) error) error {
	if opt.AppID < 1 {
		return fmt.Errorf("app id %d", opt.AppID)
	}
	if opt.AppHash == "" {
		return fmt.Errorf("app hash vazio")
	}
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

	tgOpts := telegram.Options{
		SessionStorage: store,
		Middlewares: []telegram.Middleware{
			recovery.New(ctx, newBackoff()),
			retry.New(5),
			floodWait{},
		},
		ReconnectionBackoff: func() backoff.BackOff { return newBackoff() },
	}
	if opt.setup != nil {
		opt.setup(opt.AppID, opt.AppHash, &tgOpts)
	}

	client := telegram.NewClient(opt.AppID, opt.AppHash, tgOpts)
	return client.Run(ctx, func(ctx context.Context) error {
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !status.Authorized {
			return fmt.Errorf("sessão não autorizada")
		}
		return fn(ctx, client)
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

type floodWait struct{}

func (floodWait) Handle(next tg.Invoker) telegram.InvokeFunc {
	return func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		err := next.Invoke(ctx, input, output)
		if err == nil {
			return nil
		}
		d, ok := tgerr.AsFloodWait(err)
		if !ok {
			return err
		}
		if d <= 0 {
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
}

type boltSession struct {
	db     *bbolt.DB
	bucket []byte
}

func (s *boltSession) LoadSession(context.Context) ([]byte, error) {
	var val []byte
	err := s.db.View(func(tx *bbolt.Tx) error {
		b := tx.Bucket(s.bucket)
		if b == nil {
			return fmt.Errorf("bucket %s ausente", s.bucket)
		}
		v := b.Get([]byte(sessionKey))
		if v == nil {
			return fmt.Errorf("chave %s ausente", sessionKey)
		}
		val = append([]byte(nil), v...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return val, nil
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
