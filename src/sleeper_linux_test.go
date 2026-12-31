package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReadFirstFile(t *testing.T) {
	folder := t.TempDir()
	missing, empty, first, second := filepath.Join(folder, "missing"), filepath.Join(folder, "empty"), filepath.Join(folder, "first"), filepath.Join(folder, "second")
	for name, content := range map[string]string{empty: "", first: "1", second: "2"} {
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		names  []string
		want   string
		failed bool
	}{
		{[]string{first, second}, "1", false},
		{[]string{missing, second}, "2", false}, // the first error must not be returned
		{[]string{empty, second}, "2", false},
		{[]string{missing, empty}, "", true},
	} {
		if got, err := readFirstFile(test.names...); got != test.want || (err != nil) != test.failed {
			t.Errorf("%v: got [%s], error [%v]", test.names, got, err)
		}
	}
}

// The command is only prepared, never executed
func TestShellCommand(t *testing.T) {
	commandLine := `echo "a  b" && echo $HOME | cat`
	cmd, err := shellCommand(commandLine)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/bin/sh", "-c", commandLine}; cmd.Path != want[0] || !slices.Equal(cmd.Args, want) {
		t.Errorf("got path [%s], arguments %q, want %q", cmd.Path, cmd.Args, want)
	}
}
