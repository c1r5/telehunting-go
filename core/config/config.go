package config

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config reúne os valores que os runners leem.
type Config struct {
	Messages  Messages
	Dir       string
	Namespace string
	RateLimit time.Duration
	Continue  bool
	Depth     int
	Seeds     []string
	Output    string
	JSON      bool
	Flag      Flag
}

// Messages reúne o limite e o filtro das mensagens.
type Messages struct {
	Limit     Limit
	Keywords  []string
	LinksOnly bool
}

// Limit é a faixa de mensagens aceitas.
type Limit struct {
	Min int
	Max int
}

// Flag é a flag que o comando marcou como presente.
// Ponteiro nil significa ausente.
type Flag struct {
	MessagesLimit *int
	Keywords      []string
	HasKeywords   bool
	RateLimit     *string
	Continue      *bool
	Dir           *string
	Namespace     *string
	Depth         *int
	Seeds         []string
	HasSeeds      bool
	Output        *string
	JSON          *bool
}

// FieldError é o nome do campo que interrompe a carga.
type FieldError struct {
	Field string
}

func (e *FieldError) Error() string { return e.Field }

type file struct {
	Messages *messages `json:"messages"`
}

type messages struct {
	Limit    *limit   `json:"limit"`
	Keywords []string `json:"keywords"`
}

type limit struct {
	Max *int `json:"max"`
}

func fresh() *Config {
	return &Config{
		Messages: Messages{
			Limit:     Limit{Min: 1, Max: 100},
			Keywords:  []string{},
			LinksOnly: true,
		},
	}
}

// FromFile lê config.json no diretório de trabalho.
// Arquivo ausente devolve min 1, max 100, keywords vazia e links_only true.
// max escrito substitui 100. min e links_only do JSON ficam de fora.
// Keywords saem sem espaço nas pontas e sem item vazio.
func FromFile() (*Config, error) {
	data, err := os.ReadFile("config.json")
	if err != nil {
		if os.IsNotExist(err) {
			return fresh(), nil
		}
		return nil, err
	}

	var raw file
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, &FieldError{Field: "config.json"}
	}

	cfg := fresh()
	if raw.Messages != nil {
		if raw.Messages.Limit != nil && raw.Messages.Limit.Max != nil {
			cfg.Messages.Limit.Max = *raw.Messages.Limit.Max
		}
		if raw.Messages.Keywords != nil {
			cfg.Messages.Keywords = trimList(raw.Messages.Keywords)
		}
	}
	if cfg.Messages.Limit.Max < 1 {
		return nil, &FieldError{Field: "messages.limit.max"}
	}
	return cfg, nil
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
	max := cfg.Messages.Limit.Max
	if f.MessagesLimit != nil {
		if *f.MessagesLimit < 1 {
			return nil, &FieldError{Field: "messages.limit.max"}
		}
		max = *f.MessagesLimit
	}
	keywords := cfg.Messages.Keywords
	if f.HasKeywords {
		keywords = splitKeywords(f.Keywords)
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
	cfg.Messages.Limit.Max = max
	if f.HasKeywords {
		cfg.Messages.Keywords = keywords
	}
	cfg.RateLimit = rate
	if f.Continue != nil {
		cfg.Continue = *f.Continue
	}
	if f.Dir != nil {
		cfg.Dir = *f.Dir
	}
	if f.Namespace != nil {
		cfg.Namespace = *f.Namespace
	}
	if f.Output != nil {
		cfg.Output = *f.Output
	}
	if f.JSON != nil {
		cfg.JSON = *f.JSON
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
	return f.MessagesLimit != nil ||
		f.HasKeywords ||
		f.RateLimit != nil ||
		f.Continue != nil ||
		f.Dir != nil ||
		f.Namespace != nil ||
		f.Depth != nil ||
		f.HasSeeds ||
		f.Output != nil ||
		f.JSON != nil
}

func splitKeywords(values []string) []string {
	out := []string{}
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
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
