package monitor

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/nxxhx/telehunting-go/core/model"
)

// processLog acrescenta tghunt.log no diretório do processo.
// Falha ao abrir o arquivo não interrompe o monitor.
type processLog struct {
	mu sync.Mutex
	f  *os.File
}

func openProcessLog() *processLog {
	file, err := os.OpenFile("tghunt.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return &processLog{}
	}
	return &processLog{f: file}
}

func (p *processLog) close() {
	if p == nil || p.f == nil {
		return
	}
	_ = p.f.Close()
}

func (p *processLog) line(now time.Time, format string, args ...any) {
	if p == nil || p.f == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	text := oneLine(fmt.Sprintf(format, args...))
	_, _ = fmt.Fprintf(p.f, "%s %s\n", now.UTC().Format(time.RFC3339), text)
}

func (p *processLog) targetEnd(db *gorm.DB, now time.Time, id uint, normalized string, fallback error) {
	state := ""
	last := ""
	var row model.MonitorTarget
	if err := db.First(&row, id).Error; err == nil {
		state = row.State
		last = row.LastError
		if normalized == "" {
			normalized = row.Normalized
		}
	}
	if last == "" && fallback != nil {
		last = fallback.Error()
	}
	p.line(now, "target end id=%d normalized=%s state=%s error=%s", id, normalized, state, last)
}

func (p *processLog) monitorEnd(db *gorm.DB, now time.Time, retErr error) {
	status := ""
	var round, done, failed int32
	last := ""
	var state model.MonitorState
	if err := db.First(&state, 1).Error; err == nil {
		status = state.Status
		round = state.Round
		done = state.TargetsDone
		failed = state.TargetsError
		last = state.LastError
	}
	if last == "" && retErr != nil {
		last = retErr.Error()
	}
	p.line(now, "monitor end status=%s round=%d done=%d errors=%d last_error=%s", status, round, done, failed, last)
}

func oneLine(text string) string {
	text = strings.ReplaceAll(text, "\r", " ")
	return strings.ReplaceAll(text, "\n", " ")
}
