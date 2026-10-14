package telegram

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/gotd/td/bin"
	gotd "github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/iyear/tdl/core/middlewares/recovery"
	"github.com/iyear/tdl/core/middlewares/retry"
	"github.com/nxxhx/telehunting-go/internal/log"
	"go.etcd.io/bbolt"
)

// maxFlood é o maior tempo que a espera de flood dorme.
const maxFlood = 30 * time.Second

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

// Options aponta para o arquivo bolt da sessão do tdl.
// Path vazio usa $HOME/.tdl/data/default. O bucket lido é sempre default.
type Options struct {
	Path string

	// Flood é a primeira espera do retry de FLOOD_WAIT. Zero mantém uma espera única de maxFlood.
	Flood time.Duration
}

// TelegramClient abre a sessão gravada pelo tdl a cada WithClient.
type TelegramClient struct {
	logger log.Logger
	setup  Setup

	mu   sync.Mutex
	opts Options
	api  *tg.Client // não nil enquanto WithClient está ativo
}

type activeKey struct{}

type active struct {
	client *TelegramClient
	api    *tg.Client
}

func NewTelegramClient(logger log.Logger, setup Setup) *TelegramClient {
	return &TelegramClient{logger: logger, setup: setup}
}

// Configure troca as opções da próxima sessão. A sessão aberta não muda.
func (c *TelegramClient) Configure(opts Options) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opts = opts
}

// WithClient abre o bolt, carrega a sessão, confere a autorização e chama fn.
// Arquivo, bucket ou chave ausente devolvem erro. WithClient não cria sessão.
// Um ctx derivado do fn de uma chamada ativa reaproveita a sessão: abrir de novo esperaria 1s
// pelo lock do bolt e falharia.
func (c *TelegramClient) WithClient(ctx context.Context, fn func(ctx context.Context) error) error {
	if fn == nil {
		return fmt.Errorf("fn nil")
	}
	return c.withAPI(ctx, func(ctx context.Context, _ *tg.Client) error { return fn(ctx) })
}

func (c *TelegramClient) withAPI(ctx context.Context, fn func(context.Context, *tg.Client) error) error {
	if cur, ok := ctx.Value(activeKey{}).(active); ok && cur.client == c {
		return fn(ctx, cur.api)
	}

	c.mu.Lock()
	opts := c.opts
	c.mu.Unlock()

	store, appID, appHash, err := c.openSession(ctx, opts)
	if err != nil {
		return err
	}
	defer c.closeSession(store)

	tgOpts := gotd.Options{
		SessionStorage: store,
		Middlewares: []gotd.Middleware{
			recovery.New(ctx, newBackoff()),
			retry.New(5),
			floodWait{base: opts.Flood},
		},
		ReconnectionBackoff: func() backoff.BackOff { return newBackoff() },
	}
	if c.setup != nil {
		c.setup(appID, appHash, &tgOpts)
	}

	client := gotd.NewClient(appID, appHash, tgOpts)
	return client.Run(ctx, func(ctx context.Context) error {
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		if !status.Authorized {
			return ErrUnauthorized
		}
		api := client.API()
		c.setAPI(api)
		defer c.setAPI(nil)
		return fn(context.WithValue(ctx, activeKey{}, active{client: c, api: api}), api)
	})
}

// API devolve o cliente cru da sessão aberta, ou nil fora de WithClient.
func (c *TelegramClient) API() *tg.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.api
}

func (c *TelegramClient) setAPI(api *tg.Client) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.api = api
}

func (c *TelegramClient) openSession(ctx context.Context, opts Options) (*boltSession, int, string, error) {
	path, ns, err := opts.file()
	if err != nil {
		return nil, 0, "", err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, 0, "", fmt.Errorf("sessão %s: %w", path, err)
	}

	db, err := bbolt.Open(path, 0o600, &bbolt.Options{
		Timeout:      time.Second,
		FreelistType: bbolt.FreelistArrayType,
	})
	if err != nil {
		return nil, 0, "", fmt.Errorf("abrir sessão: %w", err)
	}

	store := &boltSession{db: db, bucket: []byte(ns)}
	if _, err := store.LoadSession(ctx); err != nil {
		c.closeSession(store)
		return nil, 0, "", err
	}
	appID, appHash, err := store.app()
	if err != nil {
		c.closeSession(store)
		return nil, 0, "", err
	}
	return store, appID, appHash, nil
}

func (c *TelegramClient) closeSession(store *boltSession) {
	_ = store.db.Close()
}

func (o Options) file() (path, namespace string, err error) {
	path = o.Path
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", "", err
		}
		path = filepath.Join(home, ".tdl", "data", defaultNamespace)
	}
	return path, defaultNamespace, nil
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

func (f floodWait) Handle(next tg.Invoker) gotd.InvokeFunc {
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
	if d > maxFlood {
		d = maxFlood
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
