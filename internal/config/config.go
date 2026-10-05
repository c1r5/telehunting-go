package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config é o conteúdo de config.json usado pelo scan.
type Config struct {
	Messages Messages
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

func defaults() Config {
	return Config{
		Messages: Messages{
			Limit:     Limit{Min: 1, Max: 100},
			Keywords:  []string{},
			LinksOnly: true,
		},
	}
}

// Load lê config.json em dir.
// Arquivo ausente devolve min 1, max 100, keywords vazia e links_only true.
// max escrito no arquivo substitui 100. min e links_only do JSON são ignorados.
// keywords null ou ausente fica lista vazia. max tem de ser pelo menos 1.
func Load(dir string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return defaults(), nil
		}
		return Config{}, err
	}

	var raw file
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, err
	}

	cfg := defaults()
	if raw.Messages != nil {
		if raw.Messages.Limit != nil && raw.Messages.Limit.Max != nil {
			cfg.Messages.Limit.Max = *raw.Messages.Limit.Max
		}
		if raw.Messages.Keywords != nil {
			cfg.Messages.Keywords = raw.Messages.Keywords
		}
	}

	if cfg.Messages.Limit.Max < 1 {
		return Config{}, fmt.Errorf("messages.limit min %d max %d", cfg.Messages.Limit.Min, cfg.Messages.Limit.Max)
	}
	return cfg, nil
}
