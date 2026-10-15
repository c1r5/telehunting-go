package log

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"golang.org/x/term"
)

// Logger escreve uma linha por chamada.
type Logger interface {
	Debug(message string)
	Info(message string)
	Warn(message string)
	Error(message string)
	// SetVerbose liga ou desliga a escrita, também nos loggers derivados deste.
	SetVerbose(enabled bool)
}

// Option altera o logger criado por New.
type Option func(*settings)

type settings struct {
	color    bool
	colorSet bool
	verbose  bool
}

// WithColor liga ou desliga a cor do nível, sem olhar o destino.
func WithColor(enabled bool) Option {
	return func(s *settings) {
		s.color = enabled
		s.colorSet = true
	}
}

// WithVerbose liga a escrita. Sem a opção, ou com falso, as linhas são descartadas.
func WithVerbose(enabled bool) Option {
	return func(s *settings) {
		s.verbose = enabled
	}
}

type logger struct {
	z       zerolog.Logger
	w       io.Writer
	verbose *atomic.Bool
}

// New escreve em w. Um w nil vai para io.Discard.
func New(w io.Writer, opts ...Option) Logger {
	if w == nil {
		w = io.Discard
	}

	var s settings
	for _, opt := range opts {
		if opt != nil {
			opt(&s)
		}
	}
	color := terminal(w)
	if s.colorSet {
		color = s.color
	}
	verbose := &atomic.Bool{}
	verbose.Store(s.verbose)
	return newLogger(w, color, verbose)
}

// Redirect devolve um logger em w que segue o verbose de l. A cor depende de w.
func Redirect(l Logger, w io.Writer) Logger {
	base, ok := l.(*logger)
	if !ok {
		return l
	}
	if w == nil {
		w = io.Discard
	}
	return newLogger(w, terminal(w), base.verbose)
}

func newLogger(w io.Writer, color bool, verbose *atomic.Bool) *logger {
	cw := zerolog.ConsoleWriter{
		Out:        &oneWrite{dst: w},
		NoColor:    true,
		TimeFormat: time.RFC3339,
		PartsOrder: []string{
			zerolog.TimestampFieldName,
			zerolog.LevelFieldName,
			zerolog.CallerFieldName,
			zerolog.MessageFieldName,
		},
		FormatTimestamp: formatTimestamp,
		FormatLevel:     formatLevel(color),
		FormatCaller:    formatCaller,
		FormatMessage:   formatMessage,
	}
	return &logger{z: zerolog.New(cw), w: w, verbose: verbose}
}

func (l *logger) SetVerbose(enabled bool) { l.verbose.Store(enabled) }

func (l *logger) Debug(message string) { l.emit(zerolog.DebugLevel, message) }
func (l *logger) Info(message string)  { l.emit(zerolog.InfoLevel, message) }
func (l *logger) Warn(message string)  { l.emit(zerolog.WarnLevel, message) }
func (l *logger) Error(message string) { l.emit(zerolog.ErrorLevel, message) }

func (l *logger) emit(level zerolog.Level, message string) {
	if !l.verbose.Load() {
		return
	}
	// skip 2 soma o default do zerolog: emit e o método público ficam de fora.
	l.z.WithLevel(level).Timestamp().CallerSkipFrame(2).Caller().Msg(message)
}

func terminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

func formatTimestamp(v any) string {
	s, _ := v.(string)
	return s
}

func formatLevel(color bool) zerolog.Formatter {
	return func(v any) string {
		s, _ := v.(string)
		word := levelWord(s)
		if word == "" || !color {
			return word
		}
		return "\x1b[" + levelColor(word) + "m" + word + "\x1b[0m"
	}
}

func levelWord(s string) string {
	switch s {
	case zerolog.LevelDebugValue:
		return "DEBUG"
	case zerolog.LevelInfoValue:
		return "INFO"
	case zerolog.LevelWarnValue:
		return "WARN"
	case zerolog.LevelErrorValue:
		return "ERROR"
	default:
		return ""
	}
}

func levelColor(word string) string {
	switch word {
	case "DEBUG":
		return "34"
	case "INFO":
		return "32"
	case "WARN":
		return "33"
	case "ERROR":
		return "31"
	default:
		return ""
	}
}

func formatCaller(v any) string {
	s, ok := v.(string)
	if !ok || s == "" {
		return ""
	}
	return filepath.Base(s)
}

func formatMessage(v any) string {
	s, _ := v.(string)
	return "> " + s
}

// oneWrite junta os Write do ConsoleWriter e entrega a linha inteira de uma vez.
type oneWrite struct {
	dst io.Writer
	buf []byte
}

func (o *oneWrite) Write(p []byte) (int, error) {
	if len(o.buf) == 0 && len(p) > 0 && p[len(p)-1] == '\n' && bytes.Count(p, []byte{'\n'}) == 1 {
		n, err := o.dst.Write(p)
		if err != nil {
			return n, err
		}
		if n != len(p) {
			return n, io.ErrShortWrite
		}
		return n, nil
	}

	o.buf = append(o.buf, p...)
	i := bytes.LastIndexByte(o.buf, '\n')
	if i < 0 {
		return len(p), nil
	}
	line := o.buf[:i+1]
	n, err := o.dst.Write(line)
	if err != nil {
		return len(p), err
	}
	if n != len(line) {
		return len(p), io.ErrShortWrite
	}
	rest := append([]byte(nil), o.buf[i+1:]...)
	o.buf = rest
	return len(p), nil
}
