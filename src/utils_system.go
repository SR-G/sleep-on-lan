package main

import (
	"fmt"
	"os/exec"
	"os/user"
	"strings"
)

// Execute runs an external command, without any shell. The returned output contains both stdout and stderr
func Execute(command string) (bool, string, error) {
	// splitting head => g++ parts => rest of the command
	if command == "" {
		return false, "", fmt.Errorf("empty command received")
	}
	parts := strings.Fields(command)
	if len(parts) == 0 {
		return false, "", fmt.Errorf("empty command received")
	}
	head := parts[0]
	parts = parts[1:]

	out, err := exec.Command(head, parts...).CombinedOutput()
	output := strings.TrimSpace(string(out))
	if err != nil {
		return false, output, err
	}
	return true, output, nil
}

// executeExternalCommand runs the command line of a command, or fallback if there is none. The returned error contains the output
func executeExternalCommand(command CommandConfiguration, fallback string) error {
	commandLine := command.Command
	if commandLine == "" {
		commandLine = fallback
	}
	username := "UNDEFINED"
	if current, err := user.Current(); err == nil {
		username = current.Username + "(" + current.Uid + ")"
	}
	logger.Infof("Executing operation [%s], type [%s], command [%s], current user [%s]", command.Operation, command.CommandType, commandLine, username)
	if _, output, err := Execute(commandLine); err != nil {
		return fmt.Errorf("command line is [%s], output is : %s, error is : %w", commandLine, output, err)
	}
	return nil
}
