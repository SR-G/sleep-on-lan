package main

import (
	"context"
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
