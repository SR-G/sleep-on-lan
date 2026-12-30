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

// readFirstFile returns the content of the first file that is readable and not empty. An error is only returned if there is none
func readFirstFile(names ...string) (string, error) {
	var errs []error
	for _, name := range names {
		content, err := os.ReadFile(name)
		if err == nil && len(content) > 0 {
			return string(content), nil
		}
		if err == nil {
			err = fmt.Errorf("file [%s] is empty", name)
		}
		errs = append(errs, err)
	}
	return "", errors.Join(errs...)
}

// readMachineId : the second file only exists on some systems without systemd
func readMachineId() (string, error) {
	return readFirstFile("/etc/machine-id", "/var/lib/dbus/machine-id")
}

func readOsName() (string, error) {
	content, err := readFirstFile("/etc/os-release", "/usr/lib/os-release")
	return parseOsRelease(content), err
}
