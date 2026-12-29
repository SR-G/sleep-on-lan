package main

import (
	"errors"
	"fmt"
	"os"
)

// Used when an external command is configured without any command line
const fallbackCommandLinux = "pm-suspend"

func (conf *Configuration) RegisterDefaultCommand() {
	defaultCommand := CommandConfiguration{Operation: DEFAULT_COMMAND_SLEEP, CommandType: COMMAND_TYPE_EXTERNAL, IsDefault: true, Command: "systemctl suspend"}
	conf.Commands = []CommandConfiguration{defaultCommand}
}

func RegisterPossibleConfigurationFileNames() []PossibleConfigurationFilename {
	var possibleConfigurationFileNames []PossibleConfigurationFilename
	possibleConfigurationFileNames = append(possibleConfigurationFileNames, PossibleConfigurationFilename{"/etc/sol.json", "default configuration filename under /etc/ (linux)"})
	possibleConfigurationFileNames = append(possibleConfigurationFileNames, PossibleConfigurationFilename{"/etc/sleep-on-lan.json", "default configuration filename under /etc/ (linux)"})
	return possibleConfigurationFileNames
}

func ExecuteCommand(command CommandConfiguration) error {
	if command.CommandType != COMMAND_TYPE_EXTERNAL {
		return fmt.Errorf("unknown command type [%s]", command.CommandType)
	}
	return executeExternalCommand(command, fallbackCommandLinux)
}

// readMachineId : the second file only exists on some systems without systemd
func readMachineId() (string, error) {
	content, err := os.ReadFile("/etc/machine-id")
	if err != nil || len(content) == 0 {
		var other error
		content, other = os.ReadFile("/var/lib/dbus/machine-id")
		err = errors.Join(err, other)
	}
	return string(content), err
}

func readOsName() (string, error) {
	content, err := os.ReadFile("/etc/os-release")
	if err != nil {
		var other error
		content, other = os.ReadFile("/usr/lib/os-release")
		if other != nil {
			return "", errors.Join(err, other)
		}
	}
	return parseOsRelease(string(content)), nil
}
