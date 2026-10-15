package log

import (
	"context"
	"errors"
	"fmt"
	"time"

	gormlogger "gorm.io/gorm/logger"
)

// Gorm devolve o logger de SQL, sem cor, no destino de l e seguindo o verbose de l.
// Registro ausente não vira linha. A SQL sai sem os valores dos parâmetros.
func Gorm(l Logger) gormlogger.Interface {
	if base, ok := l.(*logger); ok {
		return &gormLog{lg: newLogger(base.w, false, base.verbose)}
	}
	return &gormLog{lg: l}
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
