package monitor

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/nxxhx/telehunting-go/core/model"
	"golang.org/x/term"
	"gorm.io/gorm"
)

const (
	cursorHide = "\x1b[?25l"
	cursorShow = "\x1b[?25h"
	clearHome  = "\x1b[H\x1b[2J"
	ansiCyan   = "\x1b[36m"
	ansiDim    = "\x1b[2m"
	ansiGreen  = "\x1b[32m"
	ansiRed    = "\x1b[31m"
	ansiReset  = "\x1b[0m"
	banner     = ` _____ ____ _   _             _            
|_   _/ ___| | | |_   _ _ __ | |_ ___ _ __ 
  | || |  _| |_| | | | | '_ \| __/ _ \ '__|
  | || |_| |  _  | |_| | | | | ||  __/ |   
  |_| \____|_| |_|\__,_|_| |_|\__\___|_|   `
)

// Terminal diz se o quadro do run deve ir para w. O teste liga o quadro sem um tty.
var Terminal = fileTerminal

func fileTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func paintFrame(rt runtime, db *gorm.DB) error {
	if !rt.screen {
		return nil
	}
	row, err := readState(db)
	if err != nil {
		return err
	}
	counts, err := countQueues(db, row.Status)
	if err != nil {
		return err
	}
	frame := clearHome + renderFrame(row, counts, rt.now())
	rt.draw.Lock()
	defer rt.draw.Unlock()
	_, err = io.WriteString(rt.out, frame)
	return err
}

func renderFrame(row model.MonitorState, counts queueCounts, now time.Time) string {
	var b strings.Builder
	b.WriteString(ansiCyan)
	b.WriteString(banner)
	b.WriteString(ansiReset)
	b.WriteString("\n\n")
	b.WriteString(ansiDim)
	b.WriteString("by c1r5")
	b.WriteString(ansiReset)
	b.WriteByte('\n')
	line := strings.Repeat("-", 64)
	b.WriteString(line)
	b.WriteByte('\n')
	writeRow(&b, "status", colorStatus(row.Status))
	writeRow(&b, "round", fmt.Sprintf("%d", row.Round))
	writeRow(&b, "phase", row.Phase)
	writeRow(&b, "started", formatUnix(row.LastStartedAt))
	writeRow(&b, "elapsed", formatElapsed(row.LastStartedAt, now))
	writeRow(&b, "next", formatUnix(row.WaitUntil))
	writeRow(&b, "workers", fmt.Sprintf("%d / %d", row.WorkersActive, row.CurrentBatch))
	writeRow(&b, "targets", fmt.Sprintf("%d", row.TargetsTotal))
	writeRow(&b, "done", fmt.Sprintf("%d", row.TargetsDone))
	writeRow(&b, "queued", fmt.Sprintf("%d", counts.queued))
	writeRow(&b, "errors", fmt.Sprintf("%d", row.TargetsError))
	writeRow(&b, "invalid", fmt.Sprintf("%d", counts.invalid))
	writeRow(&b, "found", fmt.Sprintf("%d", row.TargetsFound))
	writeRow(&b, "error", colorError(row.LastError))
	b.WriteString(line)
	b.WriteByte('\n')
	return b.String()
}

func writeRow(b *strings.Builder, name, value string) {
	fmt.Fprintf(b, "%-11s%s\n", name, value)
}

func colorStatus(status string) string {
	if status == "running" {
		return ansiGreen + status + ansiReset
	}
	return status
}

func colorError(text string) string {
	if text == "" {
		return ""
	}
	return ansiRed + text + ansiReset
}

func formatElapsed(started *int64, now time.Time) string {
	if started == nil {
		return ""
	}
	d := now.Sub(time.Unix(*started, 0))
	if d < 0 {
		d = 0
	}
	d = d.Truncate(time.Second)
	hours := int(d / time.Hour)
	minutes := int(d % time.Hour / time.Minute)
	seconds := int(d % time.Minute / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
}
