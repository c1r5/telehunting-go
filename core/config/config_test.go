package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nxxhx/telehunting-go/core/config"
)

func freshCopy(src *config.Config) *config.Config {
	cp := *src
	cp.Flag = config.Flag{}
	cp.Messages.Keywords = append([]string(nil), src.Messages.Keywords...)
	cp.Seeds = append([]string(nil), src.Seeds...)
	return &cp
}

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

	kept, err := config.FromFlags(cfg)
	if err != nil {
		t.Fatalf("FromFlags sem flag: %v", err)
	}
	if kept != cfg {
		t.Fatal("FromFlags devolveu outro ponteiro")
	}
	if kept.Messages.Limit.Max != 34 || kept.RateLimit != 0 {
		t.Fatalf("sem flag max=%d rate=%s", kept.Messages.Limit.Max, kept.RateLimit)
	}

	limit := 10
	rawRate := "12s"
	cont := true
	cfg.Flag.MessagesLimit = &limit
	cfg.Flag.HasKeywords = true
	cfg.Flag.Keywords = []string{" beta, gamma ", "extra"}
	cfg.Flag.RateLimit = &rawRate
	cfg.Flag.Continue = &cont
	depth := 2
	cfg.Flag.Depth = &depth
	cfg.Flag.HasSeeds = true
	cfg.Flag.Seeds = []string{" https://t.me/canal_a ", ""}
	applied, err := config.FromFlags(cfg)
	if err != nil {
		t.Fatalf("FromFlags: %v", err)
	}
	if applied != cfg {
		t.Fatal("FromFlags devolveu outro ponteiro")
	}
	if !flagEmpty(applied.Flag) {
		t.Fatalf("Flag depois = %+v", applied.Flag)
	}
	if applied.Messages.Limit.Max != 10 {
		t.Fatalf("max com flag = %d", applied.Messages.Limit.Max)
	}
	if len(applied.Messages.Keywords) != 3 || applied.Messages.Keywords[0] != "beta" || applied.Messages.Keywords[1] != "gamma" || applied.Messages.Keywords[2] != "extra" {
		t.Fatalf("keywords com flag = %#v", applied.Messages.Keywords)
	}
	if applied.RateLimit != 12*time.Second || !applied.Continue || applied.Depth != 2 {
		t.Fatalf("rate=%s continue=%v depth=%d", applied.RateLimit, applied.Continue, applied.Depth)
	}
	if len(applied.Seeds) != 1 || applied.Seeds[0] != "https://t.me/canal_a" {
		t.Fatalf("seeds = %#v", applied.Seeds)
	}

	viaNew := *applied
	next := 7
	viaNew.Flag.MessagesLimit = &next
	out, err := config.NewConfig(&viaNew)
	if err != nil {
		t.Fatalf("NewConfig com flag: %v", err)
	}
	if out != &viaNew || out.Messages.Limit.Max != 7 || !flagEmpty(out.Flag) {
		t.Fatalf("NewConfig = %+v", out)
	}

	statusCfg := freshCopy(applied)
	statusCfg.Depth = 0
	statusCfg.RateLimit = 0
	statusOut, err := config.FromFlags(statusCfg)
	if err != nil {
		t.Fatalf("status sem depth: %v", err)
	}
	if statusOut != statusCfg || statusOut.Depth != 0 || statusOut.RateLimit != 0 {
		t.Fatalf("status = %+v", statusOut)
	}

	badDepth := freshCopy(applied)
	zero := 0
	badDepth.Flag.Depth = &zero
	_, err = config.FromFlags(badDepth)
	var field *config.FieldError
	if !errors.As(err, &field) || field.Error() != "depth" {
		t.Fatalf("depth = %v", err)
	}

	badSeed := freshCopy(applied)
	badSeed.Flag.HasSeeds = true
	_, err = config.FromFlags(badSeed)
	field = nil
	if !errors.As(err, &field) || field.Error() != "seed_channel" {
		t.Fatalf("seed = %v", err)
	}

	badRate := freshCopy(applied)
	rawBad := "1m"
	badRate.Flag.RateLimit = &rawBad
	_, err = config.FromFlags(badRate)
	field = nil
	if !errors.As(err, &field) || field.Error() != "rate_limit" {
		t.Fatalf("rate = %v", err)
	}

	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = config.FromFile()
	field = nil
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
