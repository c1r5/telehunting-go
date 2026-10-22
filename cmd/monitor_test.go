package cmd

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"
	coretelegram "github.com/nxxhx/telehunting-go/core/telegram"
	"github.com/nxxhx/telehunting-go/internal/monitor"
	"github.com/nxxhx/telehunting-go/internal/scan"
	"github.com/nxxhx/telehunting-go/pkgs/log"

	_ "github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func TestMonitorAdd(t *testing.T) {
	t.Setenv("DATABASE_URL", "")

	code, stdout, stderr := runMonitor(t, "add", "https://t.me/exemplo")
	if code != 1 || stdout != "" || stderr != "database_url\n" {
		t.Fatalf("sem url: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	t.Setenv("DATABASE_URL", cmdDSN)
	prepareCmdDB(t)
	code, stdout, stderr = runMonitor(t, "add", "não é alvo")
	if code != 1 || stdout != "" || stderr != "monitor_target\n" {
		t.Fatalf("inválido: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	code, stdout, stderr = runMonitor(t, "add", "https://t.me/exemplo")
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("add: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	db, err := database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var row model.MonitorTarget
	if err := db.Gorm().Where("normalized = ?", "exemplo").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Input != "https://t.me/exemplo" || !row.Enabled || row.Keywords != nil || row.LookbackSeconds != nil || row.CreatedAt <= 0 ||
		row.State != "queued" || row.Presence != "" || row.Title != "" || row.Description != "" || row.Link != "" ||
		row.PeerID != nil || row.Visibility != "" || row.MessagesRead != 0 || row.LinksFound != 0 || row.Messages24h != 0 ||
		row.LastMessageAt != nil || row.LastError != "" || row.CheckedAt != nil || row.ScrapedAt != nil ||
		row.SeedTargetID != row.ID || row.FromTargetID != nil {
		t.Fatalf("alvo %#v", row)
	}

	code, stdout, stderr = runMonitor(t, "add", "https://t.me/exemplo")
	if code != 1 || stdout != "" || stderr != "alvo já existe\n" {
		t.Fatalf("duplicado: código %d stdout %q stderr %q", code, stdout, stderr)
	}
}

func TestMonitorStatus(t *testing.T) {
	t.Setenv("DATABASE_URL", "")

	code, stdout, stderr := runMonitor(t, "status")
	if code != 1 || stdout != "" || stderr != "database_url\n" {
		t.Fatalf("sem url: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	t.Setenv("DATABASE_URL", cmdDSN)
	prepareCmdDB(t)
	if _, err := database.Open(cmdDSN); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runMonitor(t, "status")
	want := "status: idle\nround: 0\nstarted:\nfinished:\ntargets: 0\ndone: 0\nbatch: 0\nerror:\nactive: 0\nqueued: 0\ninvalid: 0\nworkers: 0\nerrors: 0\nfound: 0\nphase:\nnext:\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Fatalf("status: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	db, err := database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	for _, row := range []model.MonitorTarget{
		{Input: "https://t.me/fila", Normalized: "fila", Enabled: true, State: "queued", CreatedAt: now},
		{Input: "https://t.me/sumiu", Normalized: "sumiu", Enabled: true, State: "queued", CreatedAt: now},
		{Input: "https://t.me/ruim", Normalized: "ruim", Enabled: true, State: "invalid", CreatedAt: now},
		{Input: "https://t.me/preso", Normalized: "preso", Enabled: true, State: "processing", CreatedAt: now},
		{Input: "https://t.me/feito", Normalized: "feito", Enabled: true, State: "done", CreatedAt: now},
	} {
		if err := db.Gorm().Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Gorm().Model(&model.MonitorTarget{}).Where("normalized = ?", "sumiu").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	code, stdout, stderr = runMonitor(t, "status")
	want = "status: idle\nround: 0\nstarted:\nfinished:\ntargets: 0\ndone: 0\nbatch: 0\nerror:\nactive: 0\nqueued: 2\ninvalid: 1\nworkers: 0\nerrors: 0\nfound: 0\nphase:\nnext:\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Fatalf("filas: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Model(&model.MonitorState{}).Where("id = ?", 1).Updates(map[string]any{"status": "running", "current_batch": int32(4)}).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	code, stdout, stderr = runMonitor(t, "status")
	want = "status: running\nround: 0\nstarted:\nfinished:\ntargets: 0\ndone: 0\nbatch: 4\nerror:\nactive: 1\nqueued: 2\ninvalid: 1\nworkers: 0\nerrors: 0\nfound: 0\nphase:\nnext:\n"
	if code != 0 || stdout != want || stderr != "" {
		t.Fatalf("em rodada: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Exec(`DELETE FROM monitor_state`).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	code, stdout, stderr = runMonitor(t, "status")
	if code != 1 || stdout != "" || stderr != "monitor_state\n" {
		t.Fatalf("sem linha: código %d stdout %q stderr %q", code, stdout, stderr)
	}
}

func TestMonitorRun(t *testing.T) {
	code, stdout, stderr := runMonitor(t)
	if code != 0 || stdout != "" || stderr != usageText {
		t.Fatalf("ajuda: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	t.Setenv("DATABASE_URL", "")
	code, stdout, stderr = runMonitor(t, "run")
	if code != 1 || stdout != "" || stderr != "database_url\n" {
		t.Fatalf("sem url: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	t.Setenv("DATABASE_URL", cmdDSN)
	prepareCmdDB(t)
	t.Chdir(t.TempDir())
	for _, target := range []string{"https://t.me/exemplo", "https://t.me/outro", "https://t.me/sumiu", "https://t.me/mais", "https://t.me/invalido"} {
		code, stdout, stderr = runMonitor(t, "add", target)
		if code != 0 || stdout != "" || stderr != "" {
			t.Fatalf("add %s: código %d stdout %q stderr %q", target, code, stdout, stderr)
		}
	}
	db, err := database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Model(&model.MonitorConfig{}).Where("id = ?", 1).Update("workers", 0).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	code, stdout, stderr = runMonitor(t, "run", "--session", "bolt")
	if code != 1 || stdout != "" || stderr != "workers\n" {
		t.Fatalf("workers: código %d stdout %q stderr %q", code, stdout, stderr)
	}
	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	lookback := int64(120)
	if err := db.Gorm().Model(&model.MonitorConfig{}).Where("id = ?", 1).Updates(map[string]any{
		"workers":           int32(1),
		"batch_size":        int32(100),
		"delay_min_seconds": int32(7),
		"delay_max_seconds": int32(9),
		"keywords":          model.JSON([]byte(`["beta"]`)),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Model(&model.MonitorTarget{}).Where("normalized = ?", "exemplo").Update("lookback_seconds", lookback).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Model(&model.MonitorTarget{}).Where("normalized = ?", "sumiu").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	code, stdout, stderr = runMonitor(t, "run", "--workers", "0")
	if code != 1 || stdout != "" || stderr != "workers\n" {
		t.Fatalf("flag workers: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	var cancel context.CancelFunc
	var mu sync.Mutex
	var calls []monitor.ScanCall
	var inputs []string
	var gaps [][2]int32
	var pauses []time.Duration
	var inflight, maxInflight int
	var visitErr error
	release := make(chan struct{})
	entered := make(chan struct{}, 4)
	mode := "round"
	hookContext, hookClock, hookPause, hookGap, hookVisit, hookSession := monitor.Context, monitor.Clock, monitor.Pause, monitor.Gap, monitor.Visit, monitor.Session
	hookTerminal, hookFrame := monitor.Terminal, monitor.FrameWait
	var screenOn bool
	t.Cleanup(func() {
		monitor.Context, monitor.Clock, monitor.Pause, monitor.Gap, monitor.Visit, monitor.Session = hookContext, hookClock, hookPause, hookGap, hookVisit, hookSession
		monitor.Terminal, monitor.FrameWait = hookTerminal, hookFrame
	})
	monitor.Terminal = func(io.Writer) bool { return screenOn }
	monitor.FrameWait = func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	monitor.Session = func(ctx context.Context, _ *coretelegram.TelegramClient, fn func(context.Context) error) error {
		return fn(ctx)
	}
	monitor.Context = func() (context.Context, context.CancelFunc) {
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		return ctx, cancel
	}
	monitor.Pause = func(_ context.Context, duration time.Duration) error {
		mu.Lock()
		pauses = append(pauses, duration)
		mu.Unlock()
		if duration >= time.Minute {
			return context.Canceled
		}
		return nil
	}
	monitor.Gap = func(minimum, maximum int32) time.Duration {
		mu.Lock()
		gaps = append(gaps, [2]int32{minimum, maximum})
		mu.Unlock()
		return 0
	}
	monitor.Visit = func(ctx context.Context, _ *scan.Service, cfg *config.Config, options monitor.ScanCall, logger log.Logger) error {
		if logger == nil {
			t.Errorf("log nil")
		}
		input := cfg.Seeds[0]
		if mode == "duplicate" {
			mu.Lock()
			inputs = append(inputs, input)
			mu.Unlock()
			if input == "https://t.me/exemplo" && options.OnLink != nil {
				options.OnLink(scan.Link{URL: "https://t.me/corrida", Normalized: "corrida", Kind: "username"})
			}
			return nil
		}
		if mode == "cycle" {
			mu.Lock()
			inputs = append(inputs, input)
			mu.Unlock()
			if input == "https://t.me/beta" && options.OnResolved != nil {
				options.OnResolved(scan.Entry{Error: "resolução falhou"})
			}
			return nil
		}
		if options.OnResolved != nil {
			switch input {
			case "https://t.me/exemplo":
				options.OnResolved(scan.Entry{Entity: &scan.Entity{ID: 10, Type: "channel", Title: "Exemplo", Username: "exemplo", Description: "sobre"}})
				sent := time.Now().Unix()
				writeDB, dbErr := database.Open(cmdDSN)
				if dbErr == nil {
					dbErr = writeDB.Gorm().Clauses(clause.OnConflict{DoNothing: true}).Create(&model.RawMessage{
						PeerType:        "channel",
						PeerID:          10,
						MessageID:       1,
						Constructor:     "message",
						Date:            &sent,
						Raw:             model.JSON(`{"_":"message","id":1}`),
						ScanID:          "monitor-1",
						ScannedAt:       sent,
						SeedInput:       "https://t.me/exemplo",
						SeedNormalized:  "exemplo",
						EntryInput:      "https://t.me/exemplo",
						EntryNormalized: "exemplo",
						Path:            model.JSON(`["exemplo"]`),
					}).Error
				}
				if dbErr != nil {
					mu.Lock()
					if visitErr == nil {
						visitErr = dbErr
					}
					mu.Unlock()
				}
				if options.OnEntry != nil {
					options.OnEntry(scan.Entry{MessagesRead: 3})
				}
				if options.OnLink != nil {
					options.OnLink(scan.Link{URL: "https://t.me/novolink", Normalized: "novolink", Kind: "username"})
					options.OnLink(scan.Link{URL: "https://t.me/invalido", Normalized: "invalido", Kind: "username"})
					options.OnLink(scan.Link{URL: "https://t.me/sumiu", Normalized: "sumiu", Kind: "username"})
				}
			case "https://t.me/mais":
				options.OnResolved(scan.Entry{Error: "canal sem username", Entity: &scan.Entity{ID: 11, Type: "channel", Title: "Mais"}})
			case "https://t.me/invalido":
				options.OnResolved(scan.Entry{Error: "resolução falhou"})
			}
		}
		mu.Lock()
		inputs = append(inputs, input)
		calls = append(calls, options)
		inflight++
		if inflight > maxInflight {
			maxInflight = inflight
		}
		snapshot := inflight
		mu.Unlock()
		if mode == "round" && snapshot == 2 {
			midDB, midErr := database.Open(cmdDSN)
			if midErr == nil {
				var mid model.MonitorState
				midErr = midDB.Gorm().First(&mid, 1).Error
				midDB.Close()
				if midErr == nil && (mid.WorkersActive != 2 || mid.Phase != "scanning") {
					midErr = fmt.Errorf("durante a visita: workers %d phase %q", mid.WorkersActive, mid.Phase)
				}
			}
			if midErr != nil {
				mu.Lock()
				if visitErr == nil {
					visitErr = midErr
				}
				mu.Unlock()
			}
		}
		if mode == "round" {
			entered <- struct{}{}
			<-release
		}
		mu.Lock()
		inflight--
		mu.Unlock()
		if mode == "interrupt" && input == "https://t.me/outro" {
			cancel()
			return nil
		}
		if input == "https://t.me/outro" {
			return errors.New("resolução falhou")
		}
		return nil
	}
	go func() {
		<-entered
		<-entered
		close(release)
	}()

	screenOn = true
	code, stdout, stderr = runMonitor(t, "run", "--session", "bolt", "--workers", "2")
	screenOn = false
	if visitErr != nil {
		t.Fatal(visitErr)
	}
	if code != 0 || stderr != "" || !monitorFrame(stdout) {
		t.Fatalf("rodada: código %d stdout %q stderr %q", code, stdout, stderr)
	}
	for _, gap := range gaps {
		if gap != [2]int32{7, 9} {
			t.Fatalf("atrasos = %v", gaps)
		}
	}
	if maxInflight != 2 {
		t.Fatalf("workers simultâneos = %d", maxInflight)
	}
	seen := map[string]monitor.ScanCall{}
	for i, input := range inputs {
		seen[input] = calls[i]
	}
	if len(seen) != 5 || seen["https://t.me/exemplo"].ScanID == "" || seen["https://t.me/sumiu"].ScanID != "" || seen["https://t.me/novolink"].ScanID != "monitor-3" {
		t.Fatalf("alvos = %v", inputs)
	}
	exemplo := seen["https://t.me/exemplo"]
	if exemplo.ScanID != "monitor-1" || exemplo.LookbackSeconds != 120 || len(exemplo.Keywords) != 1 || exemplo.Keywords[0] != "beta" {
		t.Fatalf("exemplo = %+v", exemplo)
	}
	outro := seen["https://t.me/outro"]
	if outro.ScanID != "monitor-1" || outro.LookbackSeconds != 3600 || len(outro.Keywords) != 1 || outro.Keywords[0] != "beta" {
		t.Fatalf("outro = %+v", outro)
	}
	mais := seen["https://t.me/mais"]
	if mais.ScanID != "monitor-2" || mais.LookbackSeconds != 3600 || len(mais.Keywords) != 1 || mais.Keywords[0] != "beta" {
		t.Fatalf("mais = %+v", mais)
	}
	invalido := seen["https://t.me/invalido"]
	if invalido.ScanID != "monitor-2" || invalido.LookbackSeconds != 3600 {
		t.Fatalf("invalido = %+v", invalido)
	}
	long := 0
	for _, pause := range pauses {
		if pause >= time.Minute {
			long++
		}
	}
	if long != 1 {
		t.Fatalf("esperas = %v", pauses)
	}
	if _, err := os.Stat("scan-state.json"); !os.IsNotExist(err) {
		t.Fatalf("scan-state.json: %v", err)
	}
	logText, err := os.ReadFile("tghunt.log")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logText), "monitor start workers=2 targets=4 batches=2") || !strings.Contains(string(logText), "monitor end status=idle round=3 done=1 errors=0 last_error=\n") || !strings.Contains(string(logText), "target start") || !strings.Contains(string(logText), "target end") || !strings.Contains(string(logText), "normalized=outro") || !strings.Contains(string(logText), "state=error error=resolução falhou") || strings.Contains(string(logText), "página") || strings.Contains(string(logText), `{"_":"message"`) {
		t.Fatalf("log = %s", logText)
	}
	state := readMonitorState(t, cmdDSN)
	if state.Status != "idle" || state.Round != 3 || state.TargetsTotal != 1 || state.TargetsDone != 1 || state.CurrentBatch != 1 || state.LastError != "" || state.LastStartedAt == nil || state.LastFinishedAt == nil || state.WorkersActive != 0 || state.TargetsError != 0 || state.TargetsFound != 0 || state.Phase != "" || state.WaitUntil != nil {
		t.Fatalf("estado = %+v", state)
	}
	rows := map[string]model.MonitorTarget{}
	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	var stored []model.MonitorTarget
	if err := db.Gorm().Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	for _, row := range stored {
		rows[row.Normalized] = row
	}
	got := rows["exemplo"]
	if got.State != "done" || got.Presence != "online" || got.Title != "Exemplo" || got.Description != "sobre" || got.Link != "https://t.me/exemplo" || got.Visibility != "public" || got.PeerID == nil || *got.PeerID != 10 || got.CheckedAt == nil || got.MessagesRead != 3 || got.LinksFound != 3 || got.Messages24h != 1 || got.LastMessageAt == nil || got.ScrapedAt == nil || got.LastError != "" {
		t.Fatalf("exemplo gravado %#v", got)
	}
	novo := rows["novolink"]
	if novo.State != "done" || !novo.Enabled || novo.FromTargetID == nil || *novo.FromTargetID != got.ID || novo.SeedTargetID != got.SeedTargetID || novo.Keywords != nil || novo.LookbackSeconds != nil {
		t.Fatalf("novolink %#v", novo)
	}
	got = rows["mais"]
	if got.State != "queued" || got.Presence != "offline" || got.Title != "Mais" || got.Link != "" || got.Visibility != "private" || got.PeerID == nil || *got.PeerID != 11 || got.CheckedAt == nil {
		t.Fatalf("mais gravado %#v", got)
	}
	got = rows["invalido"]
	if got.State != "invalid" || got.Presence != "" || got.Title != "" || got.Link != "" || got.PeerID != nil || got.CheckedAt == nil {
		t.Fatalf("invalido gravado %#v", got)
	}
	if rows["sumiu"].Enabled {
		t.Fatalf("sumiu %#v", rows["sumiu"])
	}
	got = rows["outro"]
	if got.State != "error" || got.LastError != "resolução falhou" {
		t.Fatalf("outro gravado %#v", got)
	}

	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Model(&model.MonitorState{}).Where("id = ?", 1).Update("status", "running").Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	code, stdout, stderr = runMonitor(t, "run")
	if code != 1 || stdout != "" || stderr != "monitor em execução\n" {
		t.Fatalf("em execução: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour).Unix()
	if err := db.Gorm().Model(&model.MonitorState{}).Where("id = ?", 1).Updates(map[string]any{
		"status":          "idle",
		"pass_complete":   true,
		"pass_started_at": past,
	}).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	mode = "interrupt"
	mu.Lock()
	inputs = nil
	mu.Unlock()
	code, stdout, stderr = runMonitor(t, "run")
	if code != 1 || stdout != "" || stderr != "interrompido\n" {
		t.Fatalf("interrompido: código %d stdout %q stderr %q", code, stdout, stderr)
	}
	state = readMonitorState(t, cmdDSN)
	if state.Status != "idle" || state.Round != 5 || state.TargetsDone != 0 || state.LastError != "interrompido" {
		t.Fatalf("estado interrompido = %+v", state)
	}
	mu.Lock()
	interrupted := append([]string(nil), inputs...)
	mu.Unlock()
	if len(interrupted) != 2 {
		t.Fatalf("alvos interrompidos = %v", interrupted)
	}

	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Exec(`DELETE FROM monitor_targets`).Error; err != nil {
		t.Fatal(err)
	}
	past = time.Now().Add(-2 * time.Hour).Unix()
	if err := db.Gorm().Model(&model.MonitorState{}).Where("id = ?", 1).Updates(map[string]any{
		"pass_complete":   true,
		"pass_started_at": past,
	}).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	mode = "empty"
	code, stdout, stderr = runMonitor(t, "run")
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("vazio: código %d stdout %q stderr %q", code, stdout, stderr)
	}
	state = readMonitorState(t, cmdDSN)
	if state.Status != "idle" || state.Round != 6 || state.TargetsTotal != 0 || state.TargetsDone != 0 || state.CurrentBatch != 0 || state.LastError != "" {
		t.Fatalf("estado vazio = %+v", state)
	}

	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Create(&model.MonitorTarget{
		Input:      "https://t.me/exemplo",
		Normalized: "exemplo",
		Enabled:    true,
		CreatedAt:  time.Now().Unix(),
		State:      "queued",
	}).Error; err != nil {
		t.Fatal(err)
	}
	past = time.Now().Add(-2 * time.Hour).Unix()
	if err := db.Gorm().Model(&model.MonitorState{}).Where("id = ?", 1).Updates(map[string]any{
		"pass_complete":   true,
		"pass_started_at": past,
	}).Error; err != nil {
		t.Fatal(err)
	}
	var injected sync.Once
	if err := db.Gorm().Callback().Create().Before("gorm:create").Register("test:duplicate-target", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*model.MonitorTarget)
		if !ok || row.Normalized != "corrida" {
			return
		}
		injected.Do(func() {
			sqlDB, openErr := sql.Open("pgx", cmdDSN)
			if openErr != nil {
				t.Errorf("abrir: %v", openErr)
				return
			}
			defer sqlDB.Close()
			_, execErr := sqlDB.Exec(
				`INSERT INTO monitor_targets (input, normalized, enabled, created_at, state) VALUES ($1, $2, false, $3, 'invalid')`,
				"https://t.me/corrida", "corrida", time.Now().Unix(),
			)
			if execErr != nil {
				t.Errorf("inserir corrida: %v", execErr)
			}
		})
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Gorm().Callback().Create().Remove("test:duplicate-target")
	})
	db.Close()
	mode = "duplicate"
	mu.Lock()
	inputs = nil
	mu.Unlock()
	code, stdout, stderr = runMonitor(t, "run", "--workers", "1")
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("duplicado: código %d stdout %q stderr %q", code, stdout, stderr)
	}
	mu.Lock()
	dupVisits := append([]string(nil), inputs...)
	mu.Unlock()
	if len(dupVisits) != 1 || dupVisits[0] != "https://t.me/exemplo" {
		t.Fatalf("visitas duplicadas = %v", dupVisits)
	}
	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	var corrida model.MonitorTarget
	if err := db.Gorm().Where("normalized = ?", "corrida").First(&corrida).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	if corrida.Enabled || corrida.State != "invalid" {
		t.Fatalf("corrida %#v", corrida)
	}
	state = readMonitorState(t, cmdDSN)
	if state.Status != "idle" || state.LastError != "" || state.TargetsFound != 0 {
		t.Fatalf("estado duplicado = %+v", state)
	}

	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Exec(`DELETE FROM monitor_targets`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Model(&model.MonitorConfig{}).Where("id = ?", 1).Updates(map[string]any{
		"batch_size":       int32(2),
		"interval_seconds": int64(3600),
		"workers":          int32(1),
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []model.MonitorTarget{
		{Input: "https://t.me/alpha", Normalized: "alpha", Enabled: true, CreatedAt: 1, State: "done"},
		{Input: "https://t.me/beta", Normalized: "beta", Enabled: true, CreatedAt: 2, State: "invalid"},
		{Input: "https://t.me/gamma", Normalized: "gamma", Enabled: false, CreatedAt: 3, State: "queued"},
		{Input: "https://t.me/delta", Normalized: "delta", Enabled: true, CreatedAt: 4, State: "error"},
		{Input: "https://t.me/epsilon", Normalized: "epsilon", Enabled: true, CreatedAt: 5, State: "queued"},
	} {
		if err := db.Gorm().Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Gorm().Model(&model.MonitorTarget{}).Where("normalized = ?", "gamma").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().Model(&model.MonitorTarget{}).Where("normalized IN ?", []string{"alpha", "delta"}).Update("presence", "online").Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	origin := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	var clockMu sync.Mutex
	clockNow := origin
	monitor.Clock = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clockNow
	}
	monitor.Pause = func(_ context.Context, duration time.Duration) error {
		clockMu.Lock()
		clockNow = clockNow.Add(duration)
		advanced := clockNow.Sub(origin)
		clockMu.Unlock()
		mu.Lock()
		pauses = append(pauses, duration)
		mu.Unlock()
		if advanced >= time.Hour {
			return context.Canceled
		}
		return nil
	}
	mode = "cycle"
	mu.Lock()
	inputs = nil
	pauses = nil
	mu.Unlock()
	code, stdout, stderr = runMonitor(t, "run", "--workers", "1")
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("passada: código %d stdout %q stderr %q", code, stdout, stderr)
	}
	mu.Lock()
	cycleVisits := append([]string(nil), inputs...)
	cyclePauses := append([]time.Duration(nil), pauses...)
	mu.Unlock()
	if strings.Join(cycleVisits, ",") != "https://t.me/alpha,https://t.me/delta,https://t.me/epsilon" {
		t.Fatalf("visitas da passada = %v", cycleVisits)
	}
	var hourPauses []time.Duration
	for _, pause := range cyclePauses {
		if pause > 0 {
			hourPauses = append(hourPauses, pause)
		}
	}
	if len(hourPauses) != 1 || hourPauses[0] != time.Hour {
		t.Fatalf("esperas da passada = %v", cyclePauses)
	}
	db, err = database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	var cycleRows []model.MonitorTarget
	if err := db.Gorm().Order("id").Find(&cycleRows).Error; err != nil {
		t.Fatal(err)
	}
	db.Close()
	byName := map[string]model.MonitorTarget{}
	for _, row := range cycleRows {
		byName[row.Normalized] = row
	}
	if byName["beta"].State != "invalid" || byName["gamma"].Enabled || byName["alpha"].State != "done" || byName["delta"].State != "done" || byName["epsilon"].State != "done" {
		t.Fatalf("alvos da passada %#v", byName)
	}
	state = readMonitorState(t, cmdDSN)
	if !state.PassComplete || state.ListAfterID != byName["epsilon"].ID || state.PassTargets != 3 || state.PassBatches != 3 {
		t.Fatalf("cursor da passada = %+v", state)
	}
}

func monitorFrame(stdout string) bool {
	for _, piece := range []string{
		"\x1b[H\x1b[2J",
		"|_   _/ ___|",
		"by c1r5",
		strings.Repeat("-", 64),
		"round      1",
		"workers    0 / 2",
		"done       2",
		"errors     1",
		"found      1",
	} {
		if !strings.Contains(stdout, piece) {
			return false
		}
	}
	return true
}

func readMonitorState(t *testing.T, dsn string) model.MonitorState {
	t.Helper()
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var state model.MonitorState
	if err := db.Gorm().First(&state, 1).Error; err != nil {
		t.Fatal(err)
	}
	return state
}

func runMonitor(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Execute(append([]string{"monitor"}, args...), &stdout, &stderr, nil)
	return code, stdout.String(), stderr.String()
}

const cmdDSN = "postgres://telehunting:telehunting@127.0.0.1:5432/telehunting_cmd?sslmode=disable"

func prepareCmdDB(t *testing.T) {
	t.Helper()
	sqlDB, err := sql.Open("pgx", "postgres://telehunting:telehunting@127.0.0.1:5432/telehunting?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	ctx := context.Background()
	if err := sqlDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	var exists bool
	if err := sqlDB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'telehunting_cmd')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		if _, err := sqlDB.ExecContext(ctx, `CREATE DATABASE telehunting_cmd`); err != nil {
			t.Fatal(err)
		}
	}
	db, err := database.Open(cmdDSN)
	if err != nil {
		t.Fatal(err)
	}
	gdb := db.Gorm()
	if err := gdb.Exec(`DELETE FROM raw_messages`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`DELETE FROM monitor_targets`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Save(&model.MonitorConfig{
		ID:              1,
		IntervalSeconds: 3600,
		BatchSize:       4,
		DelayMinSeconds: 30,
		DelayMaxSeconds: 60,
		LookbackSeconds: 3600,
		Keywords:        model.JSON(`[]`),
		Workers:         4,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Save(&model.MonitorState{
		ID:        1,
		Status:    "idle",
		UpdatedAt: time.Now().Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}
}
