package main

import (
	"strings"
	"testing"
)

func TestFindOperationConflicts(t *testing.T) {
	tests := []struct {
		name       string
		operations []string
		want       []string // expected content of each conflict
	}{
		{"none", []string{"sleep", "halt", "a/b", "state"}, nil},
		{"duplicate", []string{"sleep", "halt", "sleep"}, []string{"command [cmd2]"}},
		{"built-in", []string{"quit", "sleep", "state/local", "state/local/online"}, []string{"command [cmd0]", "command [cmd2]", "command [cmd3]"}},
		{"built-in twice", []string{"quit", "quit"}, []string{"built-in", "built-in"}},
		{"wildcards", []string{":a", "a*"}, []string{"command [cmd0]", "command [cmd1]"}},
		{"slashes", []string{"/a", "a/", "a b"}, []string{"command [cmd0]", "command [cmd1]"}},
		{"empty", []string{"", "sleep"}, []string{"no operation name"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var commands []CommandConfiguration
			for idx, operation := range test.operations {
				commands = append(commands, CommandConfiguration{Operation: operation, Command: "cmd" + string(rune('0'+idx))})
			}
			got := findOperationConflicts(commands)
			if len(got) != len(test.want) {
				t.Fatalf("got %q, want %d conflicts", got, len(test.want))
			}
			for idx := range got {
				if !strings.Contains(got[idx], test.want[idx]) {
					t.Errorf("got %q, want it to contain %q", got[idx], test.want[idx])
				}
			}
		})
	}
}
