package log

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	gormlogger "gorm.io/gorm/logger"
)

// Gorm devolve o logger de SQL. A escrita segue WithVerbose do logger interno.
// Registro ausente não vira linha. A SQL sai sem os valores dos parâmetros.
func Gorm(w io.Writer, verbose bool) gormlogger.Interface {
	return &gormLog{
		lg: New(w, WithVerbose(verbose), WithColor(false)),
	}
}

type gormLog struct {
	lg Logger
}

func (g *gormLog) LogMode(gormlogger.LogLevel) gormlogger.Interface { return g }

func (g *gormLog) Info(_ context.Context, msg string, args ...interface{}) {
	g.lg.Info(fmt.Sprintf(msg, args...))
}

func (g *gormLog) Warn(_ context.Context, msg string, args ...interface{}) {
	g.lg.Warn(fmt.Sprintf(msg, args...))
}

func (g *gormLog) Error(_ context.Context, msg string, args ...interface{}) {
	g.lg.Error(fmt.Sprintf(msg, args...))
}

func (g *gormLog) Trace(_ context.Context, begin time.Time, fc func() (string, int64), err error) {
	if err != nil && errors.Is(err, gormlogger.ErrRecordNotFound) {
		return
	}
	sql, rows := fc()
	label := "-"
	if rows >= 0 {
		label = fmt.Sprintf("%d", rows)
	}
	ms := float64(time.Since(begin).Nanoseconds()) / 1e6
	g.lg.Info(fmt.Sprintf("%.3fms | rows:%s | %s", ms, label, sql))
}

func (g *gormLog) ParamsFilter(_ context.Context, sql string, _ ...interface{}) (string, []interface{}) {
	return sql, nil
}
