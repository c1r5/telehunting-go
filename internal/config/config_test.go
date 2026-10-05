package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nxxhx/telehunting-go/internal/config"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()

	missing, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load sem arquivo: %v", err)
	}
	if missing.Messages.Limit.Min != 1 {
		t.Fatalf("sem arquivo Min = %d", missing.Messages.Limit.Min)
	}
	if missing.Messages.Limit.Max != 100 {
		t.Fatalf("sem arquivo Max = %d", missing.Messages.Limit.Max)
	}
	if len(missing.Messages.Keywords) != 0 {
		t.Fatalf("sem arquivo Keywords = %#v", missing.Messages.Keywords)
	}
	if !missing.Messages.LinksOnly {
		t.Fatal("sem arquivo LinksOnly false")
	}

	body := `{
  "messages": {
    "limit": { "min": 12, "max": 34 },
    "keywords": ["Alpha", "beta"],
    "links_only": false
  }
}
`
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("escrever config.json: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ler config.json: %v", err)
	}
	if string(got) != body {
		t.Fatalf("config.json = %s", got)
	}

	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Messages.Limit.Min != 1 {
		t.Fatalf("Messages.Limit.Min = %d", cfg.Messages.Limit.Min)
	}
	if cfg.Messages.Limit.Max != 34 {
		t.Fatalf("Messages.Limit.Max = %d", cfg.Messages.Limit.Max)
	}
	if len(cfg.Messages.Keywords) != 2 {
		t.Fatalf("len(Messages.Keywords) = %d", len(cfg.Messages.Keywords))
	}
	if cfg.Messages.Keywords[0] != "Alpha" {
		t.Fatalf("Messages.Keywords[0] = %q", cfg.Messages.Keywords[0])
	}
	if cfg.Messages.Keywords[1] != "beta" {
		t.Fatalf("Messages.Keywords[1] = %q", cfg.Messages.Keywords[1])
	}
	if cfg.Messages.LinksOnly != true {
		t.Fatalf("Messages.LinksOnly = %v", cfg.Messages.LinksOnly)
	}
}
