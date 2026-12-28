package main

import (
	"bytes"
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
