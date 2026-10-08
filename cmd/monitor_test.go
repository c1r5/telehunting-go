package cmd

import (
	"bytes"
	"context"
	"database/sql"
	"testing"

	"github.com/nxxhx/telehunting-go/core/database"
	"github.com/nxxhx/telehunting-go/core/model"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestMonitorAdd(t *testing.T) {
	const dsn = "postgres://telehunting:telehunting@127.0.0.1:5432/telehunting_monitor?sslmode=disable"
	recreateMonitor(t, "telehunting_monitor")
	t.Setenv("DATABASE_URL", "")

	code, stdout, stderr := runMonitor(t, "add", "https://t.me/exemplo")
	if code != 1 || stdout != "" || stderr != "database_url\n" {
		t.Fatalf("sem url: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	t.Setenv("DATABASE_URL", dsn)
	code, stdout, stderr = runMonitor(t, "add", "não é alvo")
	if code != 1 || stdout != "" || stderr != "monitor_target\n" {
		t.Fatalf("inválido: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	code, stdout, stderr = runMonitor(t, "add", "https://t.me/exemplo")
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatalf("add: código %d stdout %q stderr %q", code, stdout, stderr)
	}

	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var row model.MonitorTarget
	if err := db.Gorm().Where("normalized = ?", "exemplo").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Input != "https://t.me/exemplo" || !row.Enabled || row.Keywords != nil || row.LookbackSeconds != nil || row.CreatedAt <= 0 {
		t.Fatalf("alvo %#v", row)
	}

	code, stdout, stderr = runMonitor(t, "add", "https://t.me/exemplo")
	if code != 1 || stdout != "" || stderr != "alvo já existe\n" {
		t.Fatalf("duplicado: código %d stdout %q stderr %q", code, stdout, stderr)
	}
}

func runMonitor(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Execute(append([]string{"monitor"}, args...), &stdout, &stderr, nil)
	return code, stdout.String(), stderr.String()
}

func recreateMonitor(t *testing.T, name string) {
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
	if _, err := sqlDB.ExecContext(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
}
