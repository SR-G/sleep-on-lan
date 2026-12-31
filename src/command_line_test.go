package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseCommandLineOptions(t *testing.T) {
	generate := COMMAND_GENERATE_CONFIGURATION
	tests := []struct {
		args string
		want CommandLineOptions
	}{
		{"", CommandLineOptions{}},
		{"-c a.json", CommandLineOptions{ConfigurationFileName: "a.json"}},
		{"-c=a.json", CommandLineOptions{ConfigurationFileName: "a.json"}},
		{"--config a.json -v", CommandLineOptions{ConfigurationFileName: "a.json", Verbose: true}},
		{"--config=a.json --verbose", CommandLineOptions{ConfigurationFileName: "a.json", Verbose: true}},
		{"-config a.json -verbose", CommandLineOptions{ConfigurationFileName: "a.json", Verbose: true}},
		{"--release-console", CommandLineOptions{ReleaseConsole: true, releaseConsoleGiven: true}},
		{"--no-release-console", CommandLineOptions{releaseConsoleGiven: true}},
		{"-no-release-console -v", CommandLineOptions{Verbose: true, releaseConsoleGiven: true}},
		{"-c help", CommandLineOptions{ConfigurationFileName: "help"}},
		{"generate-configuration", CommandLineOptions{Action: generate}},
		{"--config a.json generate-configuration", CommandLineOptions{ConfigurationFileName: "a.json", Action: generate}},
		{"generate-configuration -c a.json -v", CommandLineOptions{ConfigurationFileName: "a.json", Verbose: true, Action: generate}},
	}
	for _, test := range tests {
		t.Run(test.args, func(t *testing.T) {
			var options CommandLineOptions
			var stdout, stderr bytes.Buffer
			if code, done := parseCommandLine(strings.Fields(test.args), &options, &stdout, &stderr); done {
				t.Fatalf("unexpected stop, exit code %d, stderr %q", code, stderr.String())
			}
			if options != test.want {
				t.Errorf("got %+v, want %+v", options, test.want)
			}
			if stdout.Len()+stderr.Len() > 0 {
				t.Errorf("unexpected output, stdout %q, stderr %q", stdout.String(), stderr.String())
			}
		})
	}
}

func TestParseCommandLineStops(t *testing.T) {
	tests := []struct {
		args     string
		exitCode int
		stdout   string
		stderr   string
	}{
		{"help", 0, "generate-configuration", ""},
		{"-h", 0, "--config <FILE>", ""},
		{"--help", 0, "(optional, default is 'sol.json'", ""},
		{"--help", 0, "--no-release-console", ""},
		{"version", 0, Version.String(), ""},
		{"--version", 0, Version.String(), ""},
		{"--bogus", 2, "", "--bogus"},
		{"bogus", 2, "", "bogus"},
		{"--print-config", 2, "", "--print-config"},
		{"generate-configuration extra", 2, "", "extra"},
		{"--config", 2, "", "requires a value"},
	}
	for _, test := range tests {
		t.Run(test.args, func(t *testing.T) {
			var options CommandLineOptions
			var stdout, stderr bytes.Buffer
			code, done := parseCommandLine(strings.Fields(test.args), &options, &stdout, &stderr)
			if !done || code != test.exitCode {
				t.Errorf("got exit code %d, done %v, want %d, true", code, done, test.exitCode)
			}
			for _, output := range []struct{ name, got, want string }{{"stdout", stdout.String(), test.stdout}, {"stderr", stderr.String(), test.stderr}} {
				if !strings.Contains(output.got, output.want) || (output.want == "" && output.got != "") {
					t.Errorf("%s : got %q, want %q", output.name, output.got, output.want)
				}
			}
		})
	}
}
