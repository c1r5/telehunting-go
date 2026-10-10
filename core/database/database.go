package database

import (
	"errors"
	"strings"
	"time"

	"github.com/c1r5/gormigrate"
	"github.com/nxxhx/telehunting-go/core/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DB é o Postgres aberto e migrado.
type DB struct {
	gorm *gorm.DB
}

// Open abre o DSN, cria schema_migrations e aplica as versões que ainda faltam.
// DSN vazio devolve erro. O logger do GORM fica em silêncio.
func Open(dsn string) (*DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("dsn vazio")
	}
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

// Close fecha o pool.
func (db *DB) Close() error {
	sqlDB, err := db.gorm.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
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
	return reg
}
