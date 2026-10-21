package monitor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/nxxhx/telehunting-go/pkgs/log"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

var errInterrupted = errors.New("interrompido")

// Ganchos do run. O teste troca o relógio, as esperas, a sessão, a visita e o quadro.
var (
	Context = func() (context.Context, context.CancelFunc) {
		return signal.NotifyContext(context.Background(), os.Interrupt)
	}
	Clock   = time.Now
	Pause   = wait
	Gap     = randomDelay
	Visit   = visit
	Session = func(ctx context.Context, client *telegram.TelegramClient, fn func(context.Context) error) error {
		return client.WithClient(ctx, fn)
	}
	// FrameWait bloqueia até o próximo quadro. O teste espera o cancelamento e não dorme.
	FrameWait = func(ctx context.Context) error {
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}
)

// ScanCall é o que o run passa ao scan de um alvo.
type ScanCall struct {
	ScanID          string
	LookbackSeconds int64
	Keywords        []string
	OnResolved      func(scan.Entry)
	OnEntry         func(scan.Entry)
	OnLink          func(scan.Link)
}

type runtime struct {
	now        func() time.Time
	wait       func(context.Context, time.Duration) error
	delay      func(int32, int32) time.Duration
	session    func(context.Context, func(context.Context) error) error
	scanTarget func(context.Context, string, ScanCall) error
	workers    int32
	out        io.Writer
	screen     bool
	draw       *sync.Mutex
}

func newRun(svc *Service) *cobra.Command {
	var sessionPath string
	var workers int
	command := &cobra.Command{
		Use:           "run",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			ctx, stop := Context()
			defer stop()
			if command.Flags().Changed("workers") && workers < 1 {
				return &config.FieldError{Field: "workers"}
			}
			limit := int32(0)
			if command.Flags().Changed("workers") {
				limit = int32(workers)
			}
			out := command.OutOrStdout()
			logOut := out
			screen := Terminal(out)
			if screen {
				logOut = io.Discard
			}
			return svc.run(ctx, sessionPath, log.Redirect(svc.logger, logOut), limit, out, screen)
		},
	}
	command.Flags().StringVar(&sessionPath, "session", "", "caminho do bolt")
	command.Flags().IntVar(&workers, "workers", 0, "limite de workers")
	return command
}

func (s *Service) run(ctx context.Context, sessionPath string, scanLog log.Logger, workers int32, out io.Writer, screen bool) error {
	db, err := s.database.DB()
	if err != nil {
		return err
	}
	s.client.Configure(telegram.Options{Path: sessionPath, Flood: 30 * time.Second})
	return runWith(ctx, db, runtime{
		now:   Clock,
		wait:  Pause,
		delay: Gap,
		session: func(ctx context.Context, fn func(context.Context) error) error {
			return Session(ctx, s.client, fn)
		},
		scanTarget: func(ctx context.Context, input string, call ScanCall) error {
			cfg := &config.Config{
				Depth:           0,
				Seeds:           []string{input},
				Session:         sessionPath,
				LookbackSeconds: call.LookbackSeconds,
				Messages:        config.Messages{Keywords: append([]string{}, call.Keywords...)},
			}
			return Visit(ctx, s.scanner, cfg, call, scanLog)
		},
		workers: workers,
		out:     out,
		screen:  screen,
		draw:    &sync.Mutex{},
	})
}

func runWith(ctx context.Context, db *gorm.DB, runtime runtime) (retErr error) {
	settings, globalKeywords, err := database.ReadMonitorConfig(db)
	if err != nil {
		return err
	}
	round, err := claimMonitor(db, runtime.now())
	if err != nil {
		return err
	}
	screenCtx, stopScreen := context.WithCancel(context.Background())
	var ticks sync.WaitGroup
	if runtime.screen {
		if _, err := io.WriteString(runtime.out, cursorHide); err != nil {
			stopScreen()
			if releaseErr := releaseMonitor(db, runtime.now()); releaseErr != nil {
				return errors.Join(err, releaseErr)
			}
			return err
		}
		ticks.Go(func() {
			for {
				if err := FrameWait(screenCtx); err != nil {
					return
				}
				_ = paintFrame(runtime, db)
			}
		})
	}
	defer func() {
		stopScreen()
		ticks.Wait()
		if err := releaseMonitor(db, runtime.now()); err != nil {
			retErr = errors.Join(retErr, err)
		}
		if !runtime.screen {
			return
		}
		if err := paintFrame(runtime, db); err != nil {
			retErr = errors.Join(retErr, err)
		}
		if _, err := io.WriteString(runtime.out, cursorShow); err != nil {
			retErr = errors.Join(retErr, err)
		}
	}()

	firstRound := true
	for {
		if !firstRound {
			settings, globalKeywords, err = database.ReadMonitorConfig(db)
			if err != nil {
				return err
			}
		}
		firstRound = false
		startedAt := runtime.now()
		limit := settings.Workers
		if runtime.workers > 0 {
			limit = runtime.workers
		}
		targets, err := requeueTargets(db)
		if err != nil {
			return err
		}
		round++
		if err := beginRound(db, round, targets, limit, startedAt); err != nil {
			return err
		}
		if err := paintFrame(runtime, db); err != nil {
			return err
		}

		visitAll := func(session context.Context) error {
			return runPool(ctx, session, db, runtime, settings, globalKeywords, round, limit)
		}
		if targets > 0 {
			if err := withSession(ctx, runtime.session, visitAll); err != nil {
				return err
			}
		}

		finishedAt := runtime.now()
		if err := updateMonitor(db, finishedAt, map[string]any{
			"last_finished_at": finishedAt.Unix(),
		}); err != nil {
			return err
		}
		remaining := time.Duration(settings.IntervalSeconds)*time.Second - finishedAt.Sub(startedAt)
		if remaining <= 0 {
			continue
		}
		deadline := startedAt.Add(time.Duration(settings.IntervalSeconds) * time.Second)
		if err := updateMonitor(db, finishedAt, map[string]any{
			"phase":      "waiting",
			"wait_until": deadline.Unix(),
		}); err != nil {
			return err
		}
		if err := paintFrame(runtime, db); err != nil {
			return err
		}
		if err := runtime.wait(ctx, remaining); err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}
	}
}

func runPool(ctx, session context.Context, db *gorm.DB, runtime runtime, settings model.MonitorConfig, keywords []string, round int32, limit int32) error {
	var mu sync.Mutex
	var once sync.Once
	var done int32
	var active int32
	var failed int32
	var poolErr error
	var tried []uint
	interrupt := func() error {
		var err error
		once.Do(func() {
			err = markInterrupted(db, runtime.now())
		})
		if err != nil {
			return errors.Join(errInterrupted, err)
		}
		return errInterrupted
	}
	record := func(scanErr error) error {
		mu.Lock()
		defer mu.Unlock()
		if poolErr != nil {
			return poolErr
		}
		done++
		active--
		updates := map[string]any{
			"targets_done":   done,
			"workers_active": active,
		}
		if scanErr != nil {
			failed++
			updates["targets_error"] = failed
			updates["last_error"] = scanErr.Error()
		}
		if err := updateMonitor(db, runtime.now(), updates); err != nil {
			poolErr = err
			return err
		}
		return nil
	}
	worker := func() error {
		first := true
		for {
			if ctx.Err() != nil {
				return interrupt()
			}
			if !first {
				waiting, err := queuedTargets(db)
				if err != nil {
					return err
				}
				if waiting == 0 {
					return nil
				}
				if err := runtime.wait(ctx, runtime.delay(settings.DelayMinSeconds, settings.DelayMaxSeconds)); err != nil {
					if ctx.Err() != nil || errors.Is(err, context.Canceled) {
						return interrupt()
					}
					return err
				}
				if ctx.Err() != nil {
					return interrupt()
				}
			}
			first = false
			mu.Lock()
			skip := append([]uint(nil), tried...)
			mu.Unlock()
			target, ok, err := claimTarget(db, settings.LookbackSeconds, keywords, skip)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			mu.Lock()
			tried = append(tried, target.row.ID)
			active++
			activeErr := updateMonitor(db, runtime.now(), map[string]any{"workers_active": active})
			if activeErr != nil {
				active--
			}
			mu.Unlock()
			if activeErr != nil {
				return activeErr
			}
			var messages int
			var links []scan.Link
			call := ScanCall{
				ScanID:          fmt.Sprintf("monitor-%d", round),
				LookbackSeconds: target.lookbackSeconds,
				Keywords:        append([]string{}, target.keywords...),
				OnResolved: func(entry scan.Entry) {
					_ = applyResolution(db, target.row.ID, entry, runtime.now())
				},
				OnEntry: func(entry scan.Entry) { messages = entry.MessagesRead },
				OnLink:  func(link scan.Link) { links = append(links, link) },
			}
			scanErr := runtime.scanTarget(session, target.row.Input, call)
			if ctx.Err() != nil {
				return interrupt()
			}
			var current model.MonitorTarget
			if err := db.First(&current, target.row.ID).Error; err != nil {
				if scanErr == nil {
					scanErr = err
				}
			} else if current.State == "processing" {
				if err := recordActivity(db, current, messages, len(links), call.LookbackSeconds, runtime.now(), scanErr); err != nil {
					if scanErr == nil {
						scanErr = err
					}
				} else if scanErr == nil {
					for _, link := range links {
						if err := enqueueLink(db, current, link, runtime.now()); err != nil {
							scanErr = err
							break
						}
					}
				}
			}
			if err := settleTarget(db, target.row.ID, scanErr); err != nil && scanErr == nil {
				scanErr = err
			}
			if err := record(scanErr); err != nil {
				return err
			}
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, int(limit))
	for i := range int(limit) {
		wg.Go(func() {
			errs[i] = worker()
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// withSession roda fn numa sessão do Telegram. Sessão que não abre deixa cada alvo
// tentar a própria e gravar a falha em last_error, como antes da sessão por rodada.
func withSession(ctx context.Context, session func(context.Context, func(context.Context) error) error, fn func(context.Context) error) error {
	ran := false
	var err error
	_ = session(ctx, func(ctx context.Context) error {
		ran = true
		err = fn(ctx)
		return err
	})
	if !ran {
		return fn(ctx)
	}
	return err
}

// visit roda o scan de um alvo sem estado em disco.
func visit(ctx context.Context, scanner *scan.Service, cfg *config.Config, call ScanCall, logger log.Logger) error {
	var terminal bool
	var targetErr error
	for event := range scanner.Scan(ctx, scan.Request{
		Config:  cfg,
		ID:      call.ScanID,
		NoState: true,
		Log:     logger,
	}) {
		switch event.Kind {
		case scan.ResolvedEvent:
			if call.OnResolved != nil {
				call.OnResolved(event.Entry)
			}
		case scan.EntryEvent:
			if call.OnEntry != nil {
				call.OnEntry(event.Entry)
			}
			if event.Entry.Error != "" {
				targetErr = errors.New(event.Entry.Error)
			}
		case scan.LinkEvent:
			if call.OnLink != nil {
				call.OnLink(event.Link)
			}
		case scan.DoneEvent:
			terminal = true
			if event.Canceled {
				targetErr = context.Canceled
			}
		case scan.ErrorEvent:
			terminal = true
			if event.Err == nil {
				targetErr = errors.New("erro de scan sem causa")
			} else {
				targetErr = event.Err
			}
		default:
			return fmt.Errorf("tipo de evento de scan inválido: %q", event.Kind)
		}
	}
	if !terminal {
		return errors.New("stream de scan terminou sem evento terminal")
	}
	return targetErr
}

func wait(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return nil
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func randomDelay(minimum, maximum int32) time.Duration {
	seconds := int64(minimum) + rand.Int64N(int64(maximum-minimum)+1)
	return time.Duration(seconds) * time.Second
}
