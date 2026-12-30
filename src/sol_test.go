package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
