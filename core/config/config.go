package config

import (
	"strconv"
	"strings"
	"time"
)

// Config reúne os valores que os runners leem.
type Config struct {
	Messages        Messages
	LookbackSeconds int64
	RateLimit       time.Duration
	Continue        bool
	Depth           int
	Seeds           []string
	Output          string
	JSON            bool
	Session         string
	Flag            Flag
}

// Messages reúne as palavras-chave lidas do banco.
type Messages struct {
	Keywords []string
}

// Flag é a flag que o comando marcou como presente.
// Ponteiro nil significa ausente.
type Flag struct {
	RateLimit *string
	Continue  *bool
	Session   *string
	Depth     *int
	Seeds     []string
	HasSeeds  bool
	Output    *string
	JSON      *bool
}

// FieldError é o nome do campo que interrompe a carga.
type FieldError struct {
	Field string
}

func (e *FieldError) Error() string { return e.Field }

func fresh() *Config {
	return &Config{Messages: Messages{Keywords: []string{}}}
}

// FromFlags aplica Flag em cfg, valida e devolve o mesmo ponteiro.
// Ponteiro nil em Flag deixa o campo limpo como está. RateLimit 0 permanece 0.
func FromFlags(cfg *Config) (*Config, error) {
	if cfg == nil {
		cfg = fresh()
	}
	f := cfg.Flag
	if f.Depth != nil && *f.Depth < 1 {
		return nil, &FieldError{Field: "depth"}
	}
	seeds := trimList(f.Seeds)
	if f.HasSeeds && len(seeds) == 0 {
		return nil, &FieldError{Field: "seed_channel"}
	}
	rate := cfg.RateLimit
	if f.RateLimit != nil {
		parsed, ok := parseRateLimit(*f.RateLimit)
		if !ok {
			return nil, &FieldError{Field: "rate_limit"}
		}
		rate = parsed
	}
	if f.Depth != nil {
		cfg.Depth = *f.Depth
	}
	if f.HasSeeds {
		cfg.Seeds = seeds
	}
	cfg.RateLimit = rate
	if f.Continue != nil {
		cfg.Continue = *f.Continue
	}
	if f.Session != nil {
		cfg.Session = *f.Session
	}
	if f.Output != nil {
		cfg.Output = *f.Output
	}
	if f.JSON != nil {
		cfg.JSON = *f.JSON
	}
	if cfg.Messages.Keywords == nil {
		cfg.Messages.Keywords = []string{}
	}
	cfg.Flag = Flag{}
	return cfg, nil
}

// NewConfig devolve o ponteiro limpo que o runner recebe.
// Flag ainda preenchido passa por FromFlags.
func NewConfig(cfg *Config) (*Config, error) {
	if cfg == nil {
		cfg = fresh()
	}
	if flagTouched(cfg.Flag) {
		return FromFlags(cfg)
	}
	return cfg, nil
}

func flagTouched(f Flag) bool {
	return f.RateLimit != nil ||
		f.Continue != nil ||
		f.Session != nil ||
		f.Depth != nil ||
		f.HasSeeds ||
		f.Output != nil ||
		f.JSON != nil
}

func parseRateLimit(raw string) (time.Duration, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "s")
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 10 || n > 60 {
		return 0, false
	}
	return time.Duration(n) * time.Second, true
}

func trimList(in []string) []string {
	out := []string{}
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}
