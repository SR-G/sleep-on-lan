package main

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestCriticalIsLoggedWhenOff(t *testing.T) {
	var output bytes.Buffer
	l := NewLogger(&output)
	l.SetLogLevel(LevelOff)
	l.Errorf("hidden")
	l.Criticalf("reason [%s]", "abc")
	got := output.String()
	if strings.Contains(got, "hidden") || !strings.Contains(got, "ERROR") || !strings.Contains(got, "logger_test.go:") || !strings.HasSuffix(got, " reason [abc]\n") {
		t.Errorf("got %q", got)
	}
}

func TestLogIsAlwaysOneLine(t *testing.T) {
	for message, expected := range map[string]string{
		"zz\n2026-12-31 INFO forged":      `zz\n2026-12-31 INFO forged`,
		"output\r\nsecond line":           `output\r\nsecond line`,
		"clear \x1b[2J, title \x1b]0;":    `clear \x1b[2J, title \x1b]0;`,
		"c1 \u009b2J":                     `c1 \u009b2J`,
		"\x1b[32mgreen\x1b[0m\té [C:\\a]": "\x1b[32mgreen\x1b[0m\té [C:\\a]",
	} {
		if escaped := escapeControls(message); escaped != expected {
			t.Errorf("got %q, expected %q", escaped, expected)
		}
	}

	var output strings.Builder
	NewLogger(&output).Infof("MAC [%s]", "zz\nforged")
	if strings.Count(output.String(), "\n") != 1 || !strings.HasSuffix(output.String(), "\n") {
		t.Errorf("got %q", output.String())
	}
}

func TestLogAttributes(t *testing.T) {
	var output strings.Builder
	l := NewLogger(&output)
	root := slog.New(l.handler)
	child := root.With("id", 1).WithGroup("net").With("name", "eth0")
	for _, test := range []struct {
		log      func()
		expected string
	}{
		{func() { root.Info("none") }, " none\n"},
		{func() { root.Info("m", "err", errors.New("no route"), "count", 3) }, ` m err="no route" count=3` + "\n"},
		{func() { child.Info("m", "up", true) }, " m id=1 net.name=eth0 net.up=true\n"},
		// The parent is not changed by its children
		{func() { root.Info("m", "a", "b") }, " m a=b\n"},
		{func() {
			root.Info("m", slog.Group("g", "a", 1, slog.Group("h", "b", 2)), slog.Group("", "c", 3), slog.Group("empty"))
		}, " m g.a=1 g.h.b=2 c=3\n"},
		{func() { root.Info("m", slog.Attr{}, "empty", "", "nil", nil) }, ` m empty="" nil=<nil>` + "\n"},
		{func() { root.Info("m", "mac", "zz\nforged\x1b[2J", "query", `a="b"`) }, ` m mac="zz\nforged\x1b[2J" query="a=\"b\""` + "\n"},
	} {
		output.Reset()
		test.log()
		if got := output.String(); !strings.Contains(got, "logger_test.go:") || !strings.HasSuffix(got, test.expected) {
			t.Errorf("got %q, expected %q", got, test.expected)
		}
	}

	// The level is shared
	output.Reset()
	l.SetLogLevel(slog.LevelError)
	child.Info("hidden")
	if output.Len() != 0 {
		t.Errorf("got %q", output.String())
	}
}
