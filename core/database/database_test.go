package database

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/core/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	adminDSN = "postgres://telehunting:telehunting@127.0.0.1:5432/telehunting?sslmode=disable"
	testDSN  = "postgres://telehunting:telehunting@127.0.0.1:5432/telehunting_test?sslmode=disable"
)

func TestOpen(t *testing.T) {
	recreate(t)
	seedLegacyTarget(t)
	sqlLog, stopLog := captureStderr(t)
	defer func() {
		stopLog()
		if strings.Contains(sqlLog.String(), "[rows:") || strings.Contains(sqlLog.String(), "rows:") {
			t.Errorf("stderr com sql: %s", sqlLog.String())
		}
	}()

	db, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	assertSchema(t, db.Gorm())

	rows := []model.RawMessage{sampleMessage(), sampleService(), sampleEmpty()}
	for i := range rows {
		if err := db.Gorm().Create(&rows[i]).Error; err != nil {
			t.Fatal(err)
		}
		if rows[i].ID == 0 {
			t.Fatalf("id da linha %d ficou 0", i)
		}
	}

	var got []model.RawMessage
	if err := db.Gorm().Order("message_id").Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	if len(got) != len(rows) {
		t.Fatalf("linhas: %d", len(got))
	}
	want := []model.RawMessage{rows[2], rows[0], rows[1]}
	for i := range got {
		want[i].ID = got[i].ID
		if !sameMessage(want[i], got[i]) {
			t.Fatalf("linha %d\nquero %#v\nveio %#v", got[i].MessageID, want[i], got[i])
		}
	}

	dup := sampleMessage()
	dup.ScanID = "outro-scan"
	err = db.Gorm().Create(&dup).Error
	if err == nil || !strings.Contains(err.Error(), "uidx_raw_message") {
		t.Fatalf("duplicata: %v", err)
	}

	reopened, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	if reopened != db {
		t.Fatal("segunda abertura")
	}
	db = reopened

	var count int64
	if err := db.Gorm().Model(&model.RawMessage{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("linhas depois de reabrir: %d", count)
	}
	type migration struct {
		Version     int
		Description string
		AppliedAt   int64
	}
	var applied []migration
	err = db.Gorm().Raw(`SELECT version, description, applied_at FROM schema_migrations ORDER BY version`).Scan(&applied).Error
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 6 ||
		applied[0].Version != 1 || applied[0].Description != "cria raw_messages" || applied[0].AppliedAt <= 0 ||
		applied[1].Version != 2 || applied[1].Description != "raw_messages.has_attachment" || applied[1].AppliedAt <= 0 ||
		applied[2].Version != 3 || applied[2].Description != "cria monitor_config, monitor_state e monitor_targets" || applied[2].AppliedAt <= 0 ||
		applied[3].Version != 4 || applied[3].Description != "acrescenta workers e as colunas do alvo" || applied[3].AppliedAt <= 0 ||
		applied[4].Version != 5 || applied[4].Description != "acrescenta contadores da rodada" || applied[4].AppliedAt <= 0 ||
		applied[5].Version != 6 || applied[5].Description != "acrescenta o cursor da passada" || applied[5].AppliedAt <= 0 {
		t.Fatalf("migrations %#v", applied)
	}
	var cfg model.MonitorConfig
	if err := db.Gorm().First(&cfg, 1).Error; err != nil {
		t.Fatal(err)
	}
	if cfg.IntervalSeconds != 3600 || cfg.BatchSize != 4 || cfg.DelayMinSeconds != 30 || cfg.DelayMaxSeconds != 60 || cfg.LookbackSeconds != 3600 || cfg.Workers != 4 || string(canon(cfg.Keywords)) != "[]" {
		t.Fatalf("monitor_config %#v", cfg)
	}
	read, words, err := ReadMonitorConfig(db.Gorm())
	if err != nil || read.Workers != 4 || len(words) != 0 {
		t.Fatalf("leitura workers: %#v %v %v", read, words, err)
	}
	if err := db.Gorm().Model(&model.MonitorConfig{}).Where("id = ?", 1).Update("workers", 0).Error; err != nil {
		t.Fatal(err)
	}
	_, _, err = ReadMonitorConfig(db.Gorm())
	var field *config.FieldError
	if !errors.As(err, &field) || field.Field != "workers" || field.Error() != "workers" {
		t.Fatalf("workers inválido: %v", err)
	}
	if err := db.Gorm().Model(&model.MonitorConfig{}).Where("id = ?", 1).Update("workers", 4).Error; err != nil {
		t.Fatal(err)
	}
	var state model.MonitorState
	if err := db.Gorm().First(&state, 1).Error; err != nil {
		t.Fatal(err)
	}
	if state.Status != "idle" || state.Round != 0 || state.LastStartedAt != nil || state.LastFinishedAt != nil || state.LastError != "" || state.CurrentBatch != 0 || state.TargetsTotal != 0 || state.TargetsDone != 0 || state.UpdatedAt <= 0 || state.WorkersActive != 0 || state.TargetsError != 0 || state.TargetsFound != 0 || state.Phase != "" || state.WaitUntil != nil || state.ListAfterID != 0 || state.PassStartedAt != nil || state.PassTargets != 0 || state.PassBatches != 0 || state.PassComplete {
		t.Fatalf("monitor_state %#v", state)
	}
	var targets int64
	if err := db.Gorm().Model(&model.MonitorTarget{}).Count(&targets).Error; err != nil {
		t.Fatal(err)
	}
	if targets != 1 {
		t.Fatalf("monitor_targets: %d", targets)
	}
	var legacy model.MonitorTarget
	if err := db.Gorm().Where("normalized = ?", "antigo").First(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if legacy.Input != "https://t.me/antigo" || !legacy.Enabled || legacy.CreatedAt != 10 ||
		legacy.State != "queued" || legacy.Presence != "" || legacy.Title != "" || legacy.Description != "" || legacy.Link != "" ||
		legacy.PeerID != nil || legacy.Visibility != "" || legacy.MessagesRead != 0 || legacy.LinksFound != 0 || legacy.Messages24h != 0 ||
		legacy.LastMessageAt != nil || legacy.LastError != "" || legacy.CheckedAt != nil || legacy.ScrapedAt != nil ||
		legacy.SeedTargetID != legacy.ID || legacy.FromTargetID != nil || legacy.Keywords != nil || legacy.LookbackSeconds != nil {
		t.Fatalf("alvo antigo %#v", legacy)
	}
	var targetIndex int64
	if err := db.Gorm().Raw(`SELECT COUNT(*) FROM pg_indexes
		WHERE schemaname = 'public' AND tablename = 'monitor_targets' AND indexname = 'uidx_monitor_target_normalized'`).Scan(&targetIndex).Error; err != nil {
		t.Fatal(err)
	}
	if targetIndex != 1 {
		t.Fatalf("índice do alvo: %d", targetIndex)
	}
	var columnDefault string
	err = db.Gorm().Raw(`SELECT column_default FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'raw_messages' AND column_name = 'has_attachment'`).Row().Scan(&columnDefault)
	if err != nil {
		t.Fatal(err)
	}
	if columnDefault != "false" {
		t.Fatalf("default de has_attachment: %q", columnDefault)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func captureStderr(t *testing.T) (*bytes.Buffer, func()) {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stderr
	os.Stderr = write
	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buf, read)
		close(done)
	}()
	return &buf, func() {
		os.Stderr = previous
		_ = write.Close()
		<-done
		_ = read.Close()
	}
}

func seedLegacyTarget(t *testing.T) {
	t.Helper()
	gdb, err := gorm.Open(postgres.Open(testDSN), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := gdb.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version integer PRIMARY KEY,
		description text NOT NULL,
		applied_at bigint NOT NULL
	)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, migration := range registry().GetMigrations() {
		if migration.Version > 3 {
			continue
		}
		if err := apply(gdb, migration); err != nil {
			t.Fatal(err)
		}
	}
	err = gdb.Exec(`INSERT INTO monitor_targets (input, normalized, enabled, created_at) VALUES (?, ?, ?, ?)`,
		"https://t.me/antigo", "antigo", true, 10).Error
	if err != nil {
		t.Fatal(err)
	}
}

func recreate(t *testing.T) {
	t.Helper()
	sqlDB, err := sql.Open("pgx", adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	ctx := context.Background()
	if err := sqlDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx, `DROP DATABASE IF EXISTS telehunting_test WITH (FORCE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx, `CREATE DATABASE telehunting_test`); err != nil {
		t.Fatal(err)
	}
}

func assertSchema(t *testing.T, db *gorm.DB) {
	t.Helper()
	type column struct {
		ColumnName string
		UdtName    string
		IsNullable string
	}
	var cols []column
	err := db.Raw(`SELECT column_name, udt_name, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'raw_messages'
		ORDER BY column_name`).Scan(&cols).Error
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]column{}
	for _, col := range cols {
		got[col.ColumnName] = col
	}
	want := map[string]column{
		"id":                  {"id", "int8", "NO"},
		"peer_type":           {"peer_type", "text", "NO"},
		"peer_id":             {"peer_id", "int8", "NO"},
		"message_id":          {"message_id", "int4", "NO"},
		"constructor":         {"constructor", "text", "NO"},
		"date":                {"date", "int8", "YES"},
		"edit_date":           {"edit_date", "int8", "YES"},
		"from_type":           {"from_type", "text", "YES"},
		"from_id":             {"from_id", "int8", "YES"},
		"text":                {"text", "text", "YES"},
		"out":                 {"out", "bool", "NO"},
		"mentioned":           {"mentioned", "bool", "NO"},
		"media_unread":        {"media_unread", "bool", "NO"},
		"silent":              {"silent", "bool", "NO"},
		"post":                {"post", "bool", "NO"},
		"from_scheduled":      {"from_scheduled", "bool", "NO"},
		"legacy":              {"legacy", "bool", "NO"},
		"edit_hide":           {"edit_hide", "bool", "NO"},
		"pinned":              {"pinned", "bool", "NO"},
		"noforwards":          {"noforwards", "bool", "NO"},
		"reply_to_message_id": {"reply_to_message_id", "int4", "YES"},
		"fwd_from_peer_type":  {"fwd_from_peer_type", "text", "YES"},
		"fwd_from_peer_id":    {"fwd_from_peer_id", "int8", "YES"},
		"fwd_from_message_id": {"fwd_from_message_id", "int4", "YES"},
		"fwd_date":            {"fwd_date", "int8", "YES"},
		"via_bot_id":          {"via_bot_id", "int8", "YES"},
		"grouped_id":          {"grouped_id", "int8", "YES"},
		"views":               {"views", "int4", "YES"},
		"forwards":            {"forwards", "int4", "YES"},
		"post_author":         {"post_author", "text", "YES"},
		"media_constructor":   {"media_constructor", "text", "YES"},
		"has_attachment":      {"has_attachment", "bool", "NO"},
		"action_constructor":  {"action_constructor", "text", "YES"},
		"raw":                 {"raw", "jsonb", "NO"},
		"scan_id":             {"scan_id", "text", "NO"},
		"scanned_at":          {"scanned_at", "int8", "NO"},
		"seed_input":          {"seed_input", "text", "NO"},
		"seed_normalized":     {"seed_normalized", "text", "NO"},
		"entry_input":         {"entry_input", "text", "NO"},
		"entry_normalized":    {"entry_normalized", "text", "NO"},
		"entry_depth":         {"entry_depth", "int4", "NO"},
		"entry_from":          {"entry_from", "text", "YES"},
		"path":                {"path", "jsonb", "NO"},
		"entry_entity_id":     {"entry_entity_id", "int8", "YES"},
		"entry_entity_type":   {"entry_entity_type", "text", "YES"},
		"entry_title":         {"entry_title", "text", "YES"},
		"entry_username":      {"entry_username", "text", "YES"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("colunas\nquero %#v\nveio %#v", want, got)
	}
	var indexes []string
	err = db.Raw(`SELECT indexname FROM pg_indexes
		WHERE schemaname = 'public' AND tablename = 'raw_messages'
		ORDER BY indexname`).Scan(&indexes).Error
	if err != nil {
		t.Fatal(err)
	}
	wantIndexes := []string{
		"idx_raw_messages_scan_id",
		"idx_raw_messages_seed_normalized",
		"raw_messages_pkey",
		"uidx_raw_message",
	}
	if !reflect.DeepEqual(indexes, wantIndexes) {
		t.Fatalf("índices: %v", indexes)
	}
}

func sameMessage(want, got model.RawMessage) bool {
	want.Raw = canon(want.Raw)
	got.Raw = canon(got.Raw)
	want.Path = canon(want.Path)
	got.Path = canon(got.Path)
	return reflect.DeepEqual(want, got)
}

func canon(raw model.JSON) model.JSON {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return raw
	}
	out, err := json.Marshal(value)
	if err != nil {
		return raw
	}
	return model.JSON(out)
}

func sampleMessage() model.RawMessage {
	return model.RawMessage{
		PeerType:          "channel",
		PeerID:            100,
		MessageID:         10,
		Constructor:       "message",
		Date:              i64(1_700_000_000),
		EditDate:          i64(1_700_000_100),
		FromType:          str("user"),
		FromID:            i64(42),
		Text:              str("olá https://t.me/exemplo"),
		Out:               true,
		Mentioned:         true,
		MediaUnread:       true,
		Silent:            true,
		Post:              true,
		FromScheduled:     true,
		Legacy:            true,
		EditHide:          true,
		Pinned:            true,
		Noforwards:        true,
		ReplyToMessageID:  ip(9),
		FwdFromPeerType:   str("channel"),
		FwdFromPeerID:     i64(7),
		FwdFromMessageID:  ip(3),
		FwdDate:           i64(1_699_000_000),
		ViaBotID:          i64(8),
		GroupedID:         i64(11),
		Views:             ip(20),
		Forwards:          ip(2),
		PostAuthor:        str("ana"),
		MediaConstructor:  str("messageMediaPhoto"),
		HasAttachment:     true,
		ActionConstructor: nil,
		Raw:               model.JSON(`{"_":"message","id":10}`),
		ScanID:            "scan-1",
		ScannedAt:         1_700_000_200,
		SeedInput:         "https://t.me/semente",
		SeedNormalized:    "t.me/semente",
		EntryInput:        "https://t.me/meio",
		EntryNormalized:   "t.me/meio",
		EntryDepth:        2,
		EntryFrom:         "t.me/semente",
		Path:              model.JSON(`["t.me/semente","t.me/meio"]`),
		EntryEntityID:     i64(100),
		EntryEntityType:   str("channel"),
		EntryTitle:        str("Meio"),
		EntryUsername:     str("meio"),
	}
}

func sampleService() model.RawMessage {
	return model.RawMessage{
		PeerType:          "chat",
		PeerID:            50,
		MessageID:         11,
		Constructor:       "messageService",
		Date:              i64(1_700_000_300),
		FromType:          str("user"),
		FromID:            i64(5),
		ActionConstructor: str("messageActionChatAddUser"),
		Raw:               model.JSON(`{"_":"messageService","id":11}`),
		ScanID:            "scan-1",
		ScannedAt:         1_700_000_400,
		SeedInput:         "https://t.me/semente",
		SeedNormalized:    "t.me/semente",
		EntryInput:        "grupo",
		EntryNormalized:   "grupo",
		EntryDepth:        0,
		EntryFrom:         "",
		Path:              model.JSON(`["t.me/semente"]`),
		EntryEntityID:     i64(50),
		EntryEntityType:   str("chat"),
		EntryTitle:        str("Grupo"),
	}
}

func sampleEmpty() model.RawMessage {
	return model.RawMessage{
		PeerType:        "",
		PeerID:          0,
		MessageID:       4,
		Constructor:     "messageEmpty",
		Raw:             model.JSON(`{"_":"messageEmpty","id":4}`),
		ScanID:          "scan-1",
		ScannedAt:       1_700_000_500,
		SeedInput:       "https://t.me/semente",
		SeedNormalized:  "t.me/semente",
		EntryInput:      "https://t.me/semente",
		EntryNormalized: "t.me/semente",
		EntryDepth:      0,
		EntryFrom:       "",
		Path:            model.JSON(`["t.me/semente"]`),
	}
}

func i64(v int64) *int64 { return &v }

func str(v string) *string { return &v }

func ip(v int32) *int32 { return &v }
