package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"time"
)

// Absolute path, in order to not depend on the PATH of the service
const sleepCommandDarwin = "/usr/bin/pmset sleepnow"

func (conf *Configuration) RegisterDefaultCommand() {
	defaultCommand := CommandConfiguration{Operation: DEFAULT_COMMAND_SLEEP, CommandType: COMMAND_TYPE_EXTERNAL, IsDefault: true, Command: sleepCommandDarwin}
	conf.Commands = []CommandConfiguration{defaultCommand}
}

func RegisterPossibleConfigurationFileNames() []PossibleConfigurationFilename {
	var possibleConfigurationFileNames []PossibleConfigurationFilename
	possibleConfigurationFileNames = append(possibleConfigurationFileNames, PossibleConfigurationFilename{"/etc/sol.json", "default configuration filename under /etc/ (darwin)"})
	possibleConfigurationFileNames = append(possibleConfigurationFileNames, PossibleConfigurationFilename{"/etc/sleep-on-lan.json", "default configuration filename under /etc/ (darwin)"})
	return possibleConfigurationFileNames
}

func ExecuteCommand(command CommandConfiguration) error {
	switch command.CommandType {
	case COMMAND_TYPE_EXTERNAL:
		return executeExternalCommand(command, sleepCommandDarwin)
	case COMMAND_TYPE_SHELL:
		return executeShellCommand(command)
	}
	return fmt.Errorf("unknown command type [%s]", command.CommandType)
}

// shellCommand never fails here : an error is only possible on windows
func shellCommand(commandLine string) (*exec.Cmd, error) {
	return exec.Command("/bin/sh", "-c", commandLine), nil
}

var platformUUID = regexp.MustCompile(`"IOPlatformUUID" = "([^"]+)"`)

func readMachineId() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if err != nil {
		return "", err
	}
	found := platformUUID.FindSubmatch(output)
	if found == nil {
		return "", errors.New("no IOPlatformUUID returned by ioreg")
	}
	return string(found[1]), nil
}

func readOsName() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "/usr/bin/sw_vers", "-productVersion").Output()
	if err != nil {
		return "", err
	}
	return macOSName(string(output)), nil
}

// releaseConsole : only windows starts another process for the console
func releaseConsole(force bool) {}
