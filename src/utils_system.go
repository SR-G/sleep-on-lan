package main

import (
	"errors"
	"fmt"
	"os/exec"
	"os/user"
	"strings"
	"time"
)

// Time left to read the output once a command has ended, as a process that it has left in the background may keep it open forever
const OUTPUT_WAIT_DELAY = 2 * time.Second

// Execute runs an external command, without any shell. The returned output contains both stdout and stderr
func Execute(command string) (bool, string, error) {
	// splitting head => g++ parts => rest of the command
	if command == "" {
		return false, "", fmt.Errorf("empty command received")
	}
	parts := strings.Fields(command)
	if len(parts) == 0 {
		return false, "", fmt.Errorf("no tokens in command")
	}
	head := parts[0]
	parts = parts[1:]

	cmd := exec.Command(head, parts...)
	cmd.WaitDelay = OUTPUT_WAIT_DELAY
	out, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrWaitDelay) {
		// Only returned if the command itself was successful
		logger.Debugf("Command [%s] has ended, but has left a process running in the background", command)
		err = nil
	}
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
