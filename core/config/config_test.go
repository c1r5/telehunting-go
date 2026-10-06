package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nxxhx/telehunting-go/core/config"
)

func flagEmpty(f config.Flag) bool {
	return f.MessagesLimit == nil &&
		f.Keywords == nil &&
		!f.HasKeywords &&
		f.RateLimit == nil &&
		f.Continue == nil &&
		f.Dir == nil &&
		f.Namespace == nil &&
		f.Depth == nil &&
		f.Seeds == nil &&
		!f.HasSeeds &&
		f.Output == nil &&
		f.JSON == nil
}

func TestFromFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	missing, err := config.FromFile()
	if err != nil {
		t.Fatalf("FromFile sem arquivo: %v", err)
	}
	got, err := config.NewConfig(missing)
	if err != nil {
		t.Fatalf("NewConfig sem arquivo: %v", err)
	}
	if got != missing {
		t.Fatal("NewConfig devolveu outro ponteiro")
	}
	if !flagEmpty(got.Flag) {
		t.Fatalf("Flag = %+v", got.Flag)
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
	if missing.Messages.Keywords == nil {
		t.Fatal("sem arquivo Keywords nil")
	}
	if !missing.Messages.LinksOnly {
		t.Fatal("sem arquivo LinksOnly false")
	}

	body := `{
  "messages": {
    "limit": { "min": 12, "max": 34 },
    "keywords": [" Alpha ", "beta", "  "],
    "links_only": false
  }
}
`
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("escrever config.json: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ler config.json: %v", err)
	}
	if string(written) != body {
		t.Fatalf("config.json = %s", written)
	}

	cfg, err := config.FromFile()
	if err != nil {
		t.Fatalf("FromFile: %v", err)
	}
	ready, err := config.NewConfig(cfg)
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	if ready != cfg {
		t.Fatal("NewConfig devolveu outro ponteiro")
	}
	if !flagEmpty(ready.Flag) {
		t.Fatalf("Flag = %+v", ready.Flag)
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

	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = config.FromFile()
	var field *config.FieldError
	if !errors.As(err, &field) || field.Error() != "config.json" {
		t.Fatalf("JSON inválido = %v", err)
	}

	if err := os.WriteFile(path, []byte(`{"messages":{"limit":{"max":0}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = config.FromFile()
	field = nil
	if !errors.As(err, &field) || field.Error() != "messages.limit.max" {
		t.Fatalf("max = %v", err)
	}
}
