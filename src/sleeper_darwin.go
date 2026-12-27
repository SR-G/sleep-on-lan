package main

import "os/user"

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

func ExecuteCommand(Command CommandConfiguration) {
	if Command.CommandType == COMMAND_TYPE_EXTERNAL {
		usernameAsString := "UNDEFINED"
		if user, _ := user.Current(); user != nil {
			usernameAsString = user.Username + "(" + user.Uid + ")"
		}
		logger.Infof("Executing operation [%s], type [%s], command [%s], current user [%s]", Command.Operation, Command.CommandType, Command.Command, usernameAsString)
		sleepCommandLineImplementation(Command.Command)
	} else {
		logger.Infof("Unknown command type [%s]", Command.CommandType)
	}
}

func sleepCommandLineImplementation(cmd string) {
	if cmd == "" {
		cmd = sleepCommandDarwin
	}
	logger.Infof("Sleep implementation [darwin], sleep command is [%s]", cmd)
	_, output, err := Execute(cmd)
	if err != nil {
		logger.Errorf("Can't execute command [%s], output is : %s, error is : %v", cmd, output, err)
	} else {
		logger.Infof("Command correctly executed")
	}
}
