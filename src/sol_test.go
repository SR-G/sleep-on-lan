package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SR-G/argweave"
)

func TestConfigurationFileFromCommandLine(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "custom.json")
	options := CommandLineOptions{ConfigurationFileName: fileName}

	// Never replaced by another file or by the default values, whose commands are not the expected ones
	if found, err := determineConfigurationFileName(options); err == nil || found != "" {
		t.Errorf("missing file : got [%s], error [%v]", found, err)
	}
	// Returns before any listener is started
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if exitCode := startDaemon(ctx, options); exitCode != argweave.OS_EXIT_OPTIONS_IN_ERROR {
		t.Errorf("missing file : exit code %d", exitCode)
	}

	if err := os.WriteFile(fileName, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if found, err := determineConfigurationFileName(options); err != nil || found != fileName {
		t.Errorf("existing file : got [%s], error [%v]", found, err)
	}
}

func TestBinaryFolders(t *testing.T) {
	current, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	real, link := t.TempDir(), t.TempDir()
	executable := filepath.Join(real, "sol")
	for _, test := range []struct {
		name, arg0, executable string
		expected               []string
	}{
		{"absolute path", executable, executable, []string{real}},
		{"through the PATH", "sol", executable, []string{real}},
		{"symbolic link", filepath.Join(link, "sol"), executable, []string{link, real}},
		{"relative path", filepath.Join("bin", "sol"), filepath.Join(current, "bin", "sol"), []string{filepath.Join(current, "bin")}},
		{"current folder", "." + string(filepath.Separator) + "sol", filepath.Join(current, "sol"), []string{current}},
		{"unknown executable", "sol", "", []string{current}},
	} {
		if folders := binaryFolders(test.arg0, test.executable); !slices.Equal(folders, test.expected) {
			t.Errorf("%s : got %q, expected %q", test.name, folders, test.expected)
		}
	}
}

func TestGenerateConfigurationFile(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "sol.json")
	options := CommandLineOptions{ConfigurationFileName: fileName}
	if exitCode := executeCommandGenerateConfiguration(options); exitCode != argweave.OS_EXIT_OK {
		t.Fatalf("exit code %d", exitCode)
	}
	content, err := os.ReadFile(fileName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfiguration(fileName); err != nil {
		t.Errorf("generated file refused : %v", err)
	}

	// The existing file, and thus its key, is kept
	if exitCode := executeCommandGenerateConfiguration(options); exitCode != argweave.OS_EXIT_INTERNAL_ERROR {
		t.Errorf("existing file : exit code %d", exitCode)
	}
	if after, err := os.ReadFile(fileName); err != nil || string(after) != string(content) {
		t.Errorf("existing file changed, error [%v]", err)
	}

	options.ConfigurationFileName = filepath.Join(t.TempDir(), "missing", "sol.json")
	if exitCode := executeCommandGenerateConfiguration(options); exitCode != argweave.OS_EXIT_INTERNAL_ERROR {
		t.Errorf("missing folder : exit code %d", exitCode)
	}
}

func TestConfigurationFileWithByteOrderMark(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "sol.json")
	if err := os.WriteFile(fileName, []byte("\xef\xbb\xbf"+`{"BroadcastIP": "10.0.0.255"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if conf, err := loadConfiguration(fileName); err != nil || conf.BroadcastIP != "10.0.0.255" {
		t.Errorf("got [%s], error [%v]", conf.BroadcastIP, err)
	}
}

func TestUnreadableConfigurationFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read all files")
	}
	fileName := filepath.Join(t.TempDir(), "sol.json")
	if err := os.WriteFile(fileName, []byte("{}"), 0000); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfiguration(fileName); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("got error [%v]", err)
	}
}
