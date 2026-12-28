package main

import (
	"fmt"
	"os/exec"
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
