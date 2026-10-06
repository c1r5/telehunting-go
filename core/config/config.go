package config

import (
	"encoding/json"
	"os"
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

// NewConfig devolve o ponteiro limpo que o runner recebe.
func NewConfig(cfg *Config) (*Config, error) {
	if cfg == nil {
		cfg = fresh()
	}
	return cfg, nil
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
