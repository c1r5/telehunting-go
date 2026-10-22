package database

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/c1r5/gormigrate"
	"github.com/nxxhx/telehunting-go/core/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	instance *DB
	openErr  error
	once     sync.Once
)

// DB é o Postgres aberto e migrado.
type DB struct {
	gorm *gorm.DB
}

// Open abre o DSN uma vez por processo, cria schema_migrations e aplica as versões que ainda faltam.
// Uma instância já aberta é devolvida de novo, com qualquer DSN. DSN vazio, antes dessa abertura, devolve erro.
// A abertura não escreve SQL. Quem chama troca db.Gorm().Logger quando quer o log.
// Falha de conexão ou de migração fica presa no processo.
func Open(dsn string) (*DB, error) {
	if instance != nil {
		return instance, nil
	}
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("dsn vazio")
	}
	once.Do(func() {
		instance, openErr = connect(dsn)
	})
	if instance != nil {
		return instance, nil
	}
	return nil, openErr
}

func connect(dsn string) (*DB, error) {
	gdb, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	if err := migrate(gdb); err != nil {
		if sqlDB, dbErr := gdb.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
		return nil, err
	}
	return &DB{gorm: gdb}, nil
}

// Close devolve nil. O pool permanece aberto até o processo sair.
func (db *DB) Close() error {
	if db == nil {
		return errors.New("db nulo")
	}
	return nil
}

// Gorm devolve a conexão usada por quem grava.
func (db *DB) Gorm() *gorm.DB { return db.gorm }

func migrate(db *gorm.DB) error {
	err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version integer PRIMARY KEY,
		description text NOT NULL,
		applied_at bigint NOT NULL
	)`).Error
	if err != nil {
		return err
	}
	var applied []int
	if err := db.Raw(`SELECT version FROM schema_migrations`).Scan(&applied).Error; err != nil {
		return err
	}
	have := map[int]struct{}{}
	for _, version := range applied {
		have[version] = struct{}{}
	}
	for _, migration := range registry().GetMigrations() {
		if _, ok := have[migration.Version]; ok {
			continue
		}
		if err := apply(db, migration); err != nil {
			return err
		}
	}
	return nil
}

func apply(db *gorm.DB, migration gormigrate.Migration) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := migration.Up(tx); err != nil {
			return err
		}
		return tx.Exec(
			`INSERT INTO schema_migrations (version, description, applied_at) VALUES (?, ?, ?)`,
			migration.Version, migration.Description, time.Now().Unix(),
		).Error
	})
}

func registry() *gormigrate.Registry {
	reg := gormigrate.NewRegistry()
	reg.Register(gormigrate.Migration{
		Version:     1,
		Description: "cria raw_messages",
		Up: func(db *gorm.DB) error {
			return db.AutoMigrate(&model.RawMessage{})
		},
		Down: func(db *gorm.DB) error {
			return db.Migrator().DropTable(&model.RawMessage{})
		},
	})
	reg.Register(gormigrate.Migration{
		Version:     2,
		Description: "raw_messages.has_attachment",
		Up: func(db *gorm.DB) error {
			return db.AutoMigrate(&model.RawMessage{})
		},
		Down: func(db *gorm.DB) error {
			return db.Migrator().DropColumn(&model.RawMessage{}, "HasAttachment")
		},
	})
	reg.Register(gormigrate.Migration{
		Version:     3,
		Description: "cria monitor_config, monitor_state e monitor_targets",
		Up: func(db *gorm.DB) error {
			if err := db.AutoMigrate(&model.MonitorConfig{}, &model.MonitorState{}, &model.MonitorTarget{}); err != nil {
				return err
			}
			now := time.Now().Unix()
			if err := db.Create(&model.MonitorConfig{
				ID:              1,
				IntervalSeconds: 3600,
				BatchSize:       4,
				DelayMinSeconds: 30,
				DelayMaxSeconds: 60,
				LookbackSeconds: 3600,
				Keywords:        model.JSON(`[]`),
			}).Error; err != nil {
				return err
			}
			return db.Create(&model.MonitorState{
				ID:        1,
				Status:    "idle",
				UpdatedAt: now,
			}).Error
		},
		Down: func(db *gorm.DB) error {
			return db.Migrator().DropTable(&model.MonitorTarget{}, &model.MonitorState{}, &model.MonitorConfig{})
		},
	})
	reg.Register(gormigrate.Migration{
		Version:     4,
		Description: "acrescenta workers e as colunas do alvo",
		Up: func(db *gorm.DB) error {
			if err := db.AutoMigrate(&model.MonitorConfig{}, &model.MonitorTarget{}); err != nil {
				return err
			}
			if err := db.Exec(`UPDATE monitor_config SET workers = 4 WHERE id = 1`).Error; err != nil {
				return err
			}
			return db.Exec(`UPDATE monitor_targets SET state = 'queued', seed_target_id = id WHERE seed_target_id = 0`).Error
		},
		Down: func(db *gorm.DB) error {
			if err := db.Migrator().DropColumn(&model.MonitorConfig{}, "Workers"); err != nil {
				return err
			}
			for _, column := range []string{
				"State", "Presence", "Title", "Description", "Link", "PeerID", "Visibility",
				"MessagesRead", "LinksFound", "Messages24h", "LastMessageAt", "LastError",
				"CheckedAt", "ScrapedAt", "SeedTargetID", "FromTargetID",
			} {
				if err := db.Migrator().DropColumn(&model.MonitorTarget{}, column); err != nil {
					return err
				}
			}
			return nil
		},
	})
	reg.Register(gormigrate.Migration{
		Version:     5,
		Description: "acrescenta contadores da rodada",
		Up: func(db *gorm.DB) error {
			if err := db.AutoMigrate(&model.MonitorState{}); err != nil {
				return err
			}
			return db.Exec(`UPDATE monitor_state SET workers_active = 0, targets_error = 0, targets_found = 0, phase = '' WHERE id = 1`).Error
		},
		Down: func(db *gorm.DB) error {
			for _, column := range []string{"WorkersActive", "TargetsError", "TargetsFound", "Phase", "WaitUntil"} {
				if err := db.Migrator().DropColumn(&model.MonitorState{}, column); err != nil {
					return err
				}
			}
			return nil
		},
	})
	reg.Register(gormigrate.Migration{
		Version:     6,
		Description: "acrescenta o cursor da passada",
		Up: func(db *gorm.DB) error {
			if err := db.AutoMigrate(&model.MonitorState{}); err != nil {
				return err
			}
			return db.Exec(`UPDATE monitor_state SET list_after_id = 0, pass_targets = 0, pass_batches = 0, pass_complete = false WHERE id = 1`).Error
		},
		Down: func(db *gorm.DB) error {
			for _, column := range []string{"ListAfterID", "PassStartedAt", "PassTargets", "PassBatches", "PassComplete"} {
				if err := db.Migrator().DropColumn(&model.MonitorState{}, column); err != nil {
					return err
				}
			}
			return nil
		},
	})
	return reg
}
