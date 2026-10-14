package monitor

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/signal"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/log"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
)

var errInterrupted = errors.New("interrompido")

// Ganchos do run. O teste troca o relógio, as esperas, a sessão e a visita a cada alvo.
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
)

// ScanCall é o que o run passa ao scan de um alvo.
type ScanCall struct {
	ScanID          string
	LookbackSeconds int64
	Keywords        []string
}

type runtime struct {
	now        func() time.Time
	wait       func(context.Context, time.Duration) error
	delay      func(int32, int32) time.Duration
	session    func(context.Context, func(context.Context) error) error
	scanTarget func(context.Context, string, ScanCall) error
}

func newRun(svc *Service) *cobra.Command {
	var sessionPath string
	command := &cobra.Command{
		Use:           "run",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			ctx, stop := Context()
			defer stop()
			return svc.run(ctx, sessionPath, log.Redirect(svc.logger, command.OutOrStdout()))
		},
	}
	command.Flags().StringVar(&sessionPath, "session", "", "caminho do bolt")
	return command
}

func (s *Service) run(ctx context.Context, sessionPath string, scanLog log.Logger) error {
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
	defer func() {
		if err := releaseMonitor(db, runtime.now()); err != nil {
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
		targets, err := loadTargets(db, settings.LookbackSeconds, globalKeywords)
		if err != nil {
			return err
		}
		round++
		if err := beginRound(db, round, int32(len(targets)), startedAt); err != nil {
			return err
		}

		done := int32(0)
		batches := 0
		visitAll := func(session context.Context) error {
			for start := 0; start < len(targets); start += int(settings.BatchSize) {
				batch := targets[start:min(start+int(settings.BatchSize), len(targets))]
				batches++
				if err := updateMonitor(db, runtime.now(), map[string]any{"current_batch": int32(batches)}); err != nil {
					return err
				}
				for _, target := range batch {
					if ctx.Err() != nil {
						if err := markInterrupted(db, runtime.now()); err != nil {
							return errors.Join(errInterrupted, err)
						}
						return errInterrupted
					}
					call := ScanCall{
						ScanID:          fmt.Sprintf("monitor-%d", round),
						LookbackSeconds: target.lookbackSeconds,
						Keywords:        append([]string{}, target.keywords...),
					}
					scanErr := runtime.scanTarget(session, target.row.Input, call)
					if ctx.Err() != nil {
						if err := markInterrupted(db, runtime.now()); err != nil {
							return errors.Join(errInterrupted, err)
						}
						return errInterrupted
					}
					done++
					updates := map[string]any{"targets_done": done}
					if scanErr != nil {
						updates["last_error"] = scanErr.Error()
					}
					if err := updateMonitor(db, runtime.now(), updates); err != nil {
						return err
					}
				}
				if start+len(batch) < len(targets) {
					delay := runtime.delay(settings.DelayMinSeconds, settings.DelayMaxSeconds)
					if err := runtime.wait(ctx, delay); err != nil {
						if ctx.Err() != nil || errors.Is(err, context.Canceled) {
							if updateErr := markInterrupted(db, runtime.now()); updateErr != nil {
								return errors.Join(errInterrupted, updateErr)
							}
							return errInterrupted
						}
						return err
					}
				}
			}
			return nil
		}
		if len(targets) > 0 {
			if err := withSession(ctx, runtime.session, visitAll); err != nil {
				return err
			}
		}

		finishedAt := runtime.now()
		if err := updateMonitor(db, finishedAt, map[string]any{
			"last_finished_at": finishedAt.Unix(),
			"targets_done":     done,
		}); err != nil {
			return err
		}
		remaining := time.Duration(settings.IntervalSeconds)*time.Second - finishedAt.Sub(startedAt)
		if remaining <= 0 {
			continue
		}
		if err := runtime.wait(ctx, remaining); err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}
	}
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
		case scan.EntryEvent:
			if event.Entry.Error != "" {
				targetErr = errors.New(event.Entry.Error)
			}
		case scan.LinkEvent:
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
