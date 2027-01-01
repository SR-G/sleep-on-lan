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
	return run(exec.Command(head, parts...), command)
}

// run executes a prepared command, commandLine being only used in the logs. The returned output contains both stdout and stderr
func run(cmd *exec.Cmd, commandLine string) (bool, string, error) {
	cmd.WaitDelay = OUTPUT_WAIT_DELAY
	out, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrWaitDelay) {
		// Only returned if the command itself was successful
		logger.Debugf("Command [%s] has ended, but has left a process running in the background", colorer.Yellow(commandLine))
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
	logExecution(command, commandLine)
	_, output, err := Execute(commandLine)
	return executionError(commandLine, output, err)
}

// executeShellCommand has the command line interpreted by the shell of the system (see shellCommand). The returned error contains the output
func executeShellCommand(command CommandConfiguration) error {
	if strings.TrimSpace(command.Command) == "" {
		return errors.New("empty shell command")
	}
	cmd, err := shellCommand(command.Command)
	if err != nil {
		return fmt.Errorf("no shell available : %w", err)
	}
	logExecution(command, command.Command)
	_, output, err := run(cmd, command.Command)
	return executionError(command.Command, output, err)
}

func logExecution(command CommandConfiguration, commandLine string) {
	username := "UNDEFINED"
	if current, err := user.Current(); err == nil {
		username = current.Username + "(" + current.Uid + ")"
	}
	logger.Infof("Executing operation [%s], type [%s], command [%s], current user [%s]", colorer.Green(command.Operation), colorer.Green(command.CommandType), colorer.Green(commandLine), colorer.Green(username))
}

func executionError(commandLine string, output string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("command line is [%s], output is : %s, error is : %w", commandLine, output, err)
}
