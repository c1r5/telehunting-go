package database

import (
	"os"
	"strings"
	"sync"

	"github.com/nxxhx/telehunting-go/core/config"
	"github.com/nxxhx/telehunting-go/internal/log"
	"gorm.io/gorm"
)

// Provider abre o banco só quando um comando pede. A montagem não lê DATABASE_URL.
type Provider struct {
	logger log.Logger

	mu sync.Mutex
	db *gorm.DB
}

func NewProvider(logger log.Logger) *Provider {
	return &Provider{logger: logger}
}

// DB lê DATABASE_URL e abre o banco na primeira chamada. As seguintes devolvem a mesma conexão.
// URL vazia devolve o campo database_url. A SQL sai no logger do Provider, em modo verbose.
func (p *Provider) DB() (*gorm.DB, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.db != nil {
		return p.db, nil
	}
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		return nil, &config.FieldError{Field: "database_url"}
	}
	opened, err := Open(dsn)
	if err != nil {
		return nil, err
	}
	p.db = opened.Gorm().Session(&gorm.Session{Logger: log.Gorm(p.logger)})
	return p.db, nil
}
