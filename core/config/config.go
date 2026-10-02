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
	Limit     *limit   `json:"limit"`
	Keywords  []string `json:"keywords"`
	LinksOnly *bool    `json:"links_only"`
}

type limit struct {
	Min *int `json:"min"`
	Max *int `json:"max"`
}

// Load lê config.json em dir.
// Campo ausente em messages fica com min 10, max 100, keywords vazia e links_only false.
// keywords null vira lista vazia. min tem de ser pelo menos 1 e max pelo menos min.
func Load(dir string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return Config{}, err
	}

	var raw file
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, err
	}

	cfg := Config{
		Messages: Messages{
			Limit:    Limit{Min: 10, Max: 100},
			Keywords: []string{},
		},
	}
	if raw.Messages != nil {
		if raw.Messages.Limit != nil {
			if raw.Messages.Limit.Min != nil {
				cfg.Messages.Limit.Min = *raw.Messages.Limit.Min
			}
			if raw.Messages.Limit.Max != nil {
				cfg.Messages.Limit.Max = *raw.Messages.Limit.Max
			}
		}
		if raw.Messages.Keywords != nil {
			cfg.Messages.Keywords = raw.Messages.Keywords
		}
		if raw.Messages.LinksOnly != nil {
			cfg.Messages.LinksOnly = *raw.Messages.LinksOnly
		}
	}

	if cfg.Messages.Limit.Min < 1 || cfg.Messages.Limit.Max < cfg.Messages.Limit.Min {
		return Config{}, fmt.Errorf("messages.limit min %d max %d", cfg.Messages.Limit.Min, cfg.Messages.Limit.Max)
	}
	return cfg, nil
}
