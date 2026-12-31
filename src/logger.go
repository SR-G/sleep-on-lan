package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// LevelOff is above every level in use : nothing is logged
const LevelOff = slog.LevelError + 4

// Colors come first, in order to be recognized as a whole. Tabs are harmless
var colorOrControl = regexp.MustCompile(`\x1b\[[0-9;]*m|[\x00-\x08\x0a-\x1f\x7f-\x{9f}]`)

// escapeControls keeps a message on a single line : it may contain what anybody has sent through HTTP, who could otherwise forge other lines
// or send commands to the terminal. Only the colors are kept
func escapeControls(message string) string {
	return colorOrControl.ReplaceAllStringFunc(message, func(found string) string {
		if strings.HasPrefix(found, "\x1b[") {
			return found
		}
		return strings.Trim(strconv.QuoteToASCII(found), `"`)
	})
}

// LineHandler is a slog handler writing plain text lines ("date LEVEL   file:line message key=value group.key=value").
// The level is padded to the longest one (WARNING), so that what follows is always aligned.
// The slog TextHandler can't be used, as it would escape the colors found in the messages.
// Unlike in the messages, colors are escaped in the attributes.
type LineHandler struct {
	*lineOutput
	attributes string // the ones of WithAttrs, already formatted
	group      string // the ones of WithGroup, each one followed by a dot
}

// lineOutput is shared by a handler and all the ones created from it
type lineOutput struct {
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

	var attributes strings.Builder
	attributes.WriteString(h.attributes)
	record.Attrs(func(attr slog.Attr) bool {
		appendAttribute(&attributes, h.group, attr)
		return true
	})

	h.mutex.Lock()
	defer h.mutex.Unlock()
	_, err := fmt.Fprintf(h.writer, "%s %-7s %s:%d %s%s\n", record.Time.Local().Format("2006-01-02 15:04:05"), level, file, line, escapeControls(record.Message), attributes.String())
	return err
}

func (h *LineHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	var attributes strings.Builder
	attributes.WriteString(h.attributes)
	for _, attr := range attrs {
		appendAttribute(&attributes, h.group, attr)
	}
	return &LineHandler{lineOutput: h.lineOutput, attributes: attributes.String(), group: h.group}
}

func (h *LineHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &LineHandler{lineOutput: h.lineOutput, attributes: h.attributes, group: h.group + name + "."}
}

// appendAttribute writes " key=value", preceded by the names of the groups. Empty attributes are ignored, as requested by slog.Handler
func appendAttribute(result *strings.Builder, group string, attr slog.Attr) {
	value := attr.Value.Resolve()
	if attr.Key == "" && value.Equal(slog.Value{}) {
		return
	}
	if value.Kind() == slog.KindGroup {
		// The attributes of a group without name belong to the parent
		if attr.Key != "" {
			group += attr.Key + "."
		}
		for _, child := range value.Group() {
			appendAttribute(result, group, child)
		}
		return
	}
	result.WriteString(" ")
	result.WriteString(quoteIfNeeded(group + attr.Key))
	result.WriteString("=")
	result.WriteString(quoteIfNeeded(value.String()))
}

// quoteIfNeeded keeps the attributes on a single line, and distinguishable from each other
func quoteIfNeeded(text string) string {
	if text == "" || strings.ContainsFunc(text, func(r rune) bool { return r == '=' || r == '"' || unicode.IsSpace(r) || !unicode.IsPrint(r) }) {
		return strconv.Quote(text)
	}
	return text
}

// Logger adds printf-like methods on top of slog
type Logger struct {
	handler *LineHandler
}

// NewLogger creates a logger, with INFO as default level
func NewLogger(writer io.Writer) *Logger {
	return &Logger{handler: &LineHandler{lineOutput: &lineOutput{writer: writer}}}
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
