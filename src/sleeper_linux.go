package main

import "fmt"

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
