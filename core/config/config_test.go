package config_test

import (
	"errors"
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
	return f.RateLimit == nil &&
		f.Continue == nil &&
		f.Session == nil &&
		f.Depth == nil &&
		f.Seeds == nil &&
		!f.HasSeeds &&
		f.Output == nil &&
		f.JSON == nil
}

func TestFromFlags(t *testing.T) {
	cfg := config.Config{Messages: config.Messages{Keywords: []string{"alpha"}}}
	kept, err := config.FromFlags(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	if kept != &cfg || kept.RateLimit != 0 || len(kept.Messages.Keywords) != 1 {
		t.Fatalf("sem flag = %+v", kept)
	}

	rawRate := "12s"
	cont := true
	sessionPath := "/tmp/session"
	depth := 2
	cfg.Flag.RateLimit = &rawRate
	cfg.Flag.Continue = &cont
	cfg.Flag.Session = &sessionPath
	cfg.Flag.Depth = &depth
	cfg.Flag.HasSeeds = true
	cfg.Flag.Seeds = []string{" https://t.me/canal_a ", ""}
	applied, err := config.FromFlags(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	if applied != &cfg || !flagEmpty(applied.Flag) {
		t.Fatalf("Flag depois = %+v", applied.Flag)
	}
	if applied.RateLimit != 12*time.Second || !applied.Continue || applied.Depth != 2 || applied.Session != sessionPath {
		t.Fatalf("aplicado = %+v", applied)
	}
	if len(applied.Seeds) != 1 || applied.Seeds[0] != "https://t.me/canal_a" {
		t.Fatalf("seeds = %#v", applied.Seeds)
	}

	viaNew := *applied
	nextRate := "15"
	viaNew.Flag.RateLimit = &nextRate
	out, err := config.NewConfig(&viaNew)
	if err != nil || out != &viaNew || out.RateLimit != 15*time.Second || !flagEmpty(out.Flag) {
		t.Fatalf("NewConfig = %+v %v", out, err)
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
}
