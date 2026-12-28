package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// LevelOff is above every level in use : nothing is logged
const LevelOff = slog.LevelError + 4

// LineHandler is a slog handler writing plain text lines ("date LEVEL   file:line message").
// The level is padded to the longest one (WARNING), so that what follows is always aligned.
// The slog TextHandler can't be used, as it would escape the colors found in the messages.
// Attributes and groups are ignored, everything is expected to be in the message.
type LineHandler struct {
	mutex  sync.Mutex
	writer io.Writer
	level  slog.LevelVar
}

func (h *LineHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h *LineHandler) Handle(_ context.Context, record slog.Record) error {
	level := record.Level.String()
	if record.Level == slog.LevelWarn {
		level = "WARNING"
	}

	file, line := "???", 0
	if source := record.Source(); source != nil {
		// Just get the basename from the filename
		file, line = filepath.Base(source.File), source.Line
	}

	h.mutex.Lock()
	defer h.mutex.Unlock()
	_, err := fmt.Fprintf(h.writer, "%s %-7s %s:%d %s\n", record.Time.Local().Format("2006-01-02 15:04:05"), level, file, line, record.Message)
	return err
}

func (h *LineHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }

func (h *LineHandler) WithGroup(_ string) slog.Handler { return h }

// Logger adds printf-like methods on top of slog
type Logger struct {
	handler *LineHandler
}

// NewLogger creates a logger, with INFO as default level
func NewLogger(writer io.Writer) *Logger {
	return &Logger{handler: &LineHandler{writer: writer}}
}

var logger = NewLogger(os.Stderr)

func (l *Logger) SetLogLevel(level slog.Level) {
	l.handler.level.Set(level)
}

func (l *Logger) Debugf(format string, args ...any) { l.logf(slog.LevelDebug, false, format, args...) }

func (l *Logger) Infof(format string, args ...any) { l.logf(slog.LevelInfo, false, format, args...) }

func (l *Logger) Warningf(format string, args ...any) { l.logf(slog.LevelWarn, false, format, args...) }

func (l *Logger) Errorf(format string, args ...any) { l.logf(slog.LevelError, false, format, args...) }

// Criticalf logs an error whatever the log level is, even OFF : to be used when the program is about to stop because of it.
// It does not end the process by itself
func (l *Logger) Criticalf(format string, args ...any) {
	l.logf(slog.LevelError, true, format, args...)
}

// logf has to be called directly by the exported methods, as the number of skipped stack frames is fixed.
// force ignores the log level
func (l *Logger) logf(level slog.Level, force bool, format string, args ...any) {
	ctx := context.Background()
	if !force && !l.handler.Enabled(ctx, level) {
		return
	}

	// Skip runtime.Callers, logf and Infof (or similar), in order to report the location of the real caller
	var pcs [1]uintptr
	runtime.Callers(3, pcs[:])

	// Without arguments, the message is kept as is : it may contain some "%"
	message := strings.TrimSuffix(format, "\n")
	if len(args) > 0 {
		message = fmt.Sprintf(message, args...)
	}
	_ = l.handler.Handle(ctx, slog.NewRecord(time.Now(), level, message, pcs[0]))
}
