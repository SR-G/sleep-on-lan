package main

import (
	"fmt"
	"io"

	"github.com/SR-G/argweave"
	"github.com/SR-G/argweave/preparse"
)

const COMMAND_GENERATE_CONFIGURATION CommandLineAction = "generate-configuration"

const flagReleaseConsole = "release-console"

// CommandLineAction is the optional action to run instead of starting the daemon
type CommandLineAction string

// EnumValues lists the accepted actions (argweave.Enum)
func (CommandLineAction) EnumValues() []string {
	return []string{string(COMMAND_GENERATE_CONFIGURATION)}
}

// Both update README.md, with the same settings as in parseCommandLine. No version, as it would have to be updated for each release
//go:generate go run github.com/SR-G/argweave/cmd/weavehelp -type=CommandLineOptions -file=command_line.go -name=sleep-on-lan -description "Daemon allowing to send a linux, windows or macOS computer to sleep" -disable-print-config -no-config-flag -max-width=0 -edit=../README.md
//go:generate go run github.com/SR-G/argweave/cmd/weavedoc -type=CommandLineOptions -file=command_line.go -fields=long,short,description -edit=../README.md

// CommandLineOptions is filled by argweave from the command line
type CommandLineOptions struct {
	ConfigurationFileName string            `arg:"short=c,long=config,value_name=file,help=Configuration file to use (optional\\, default is 'sol.json' next to the binary)"`
	Verbose               bool              `arg:"short=v,long=verbose,help=Force DEBUG log level (will override what may be defined in JSON configuration)"`
	ReleaseConsole        bool              `arg:"long=release-console,help=Windows only : always release the console at startup\\, or never with --no-release-console (default : only when nobody can see it\\, like for a service)"`
	Action                CommandLineAction `arg:"positional,value_name=command,help=Optional command (generate-configuration : generate a default configuration JSON file)"`

	// Whether --release-console or --no-release-console was given : otherwise, the daemon decides by itself
	releaseConsoleGiven bool
}

// "sol help" and "sol version" are aliases of the corresponding flags
func expandCommandAliases(args []string) ([]string, error) {
	if len(args) > 0 && (args[0] == "help" || args[0] == "version") {
		args[0] = "--" + args[0]
	}
	return args, nil
}

// parseCommandLine fills options from args. When done is true, the program has to stop with the returned exit code (help or version displayed, or invalid arguments)
func parseCommandLine(args []string, options *CommandLineOptions, stdout, stderr io.Writer) (exitCode int, done bool) {
	parser, err := argweave.New(options, argweave.AppConfig{
		Name:        "sleep-on-lan",
		Version:     Version.GetVersion(),
		Description: "Daemon allowing to send a linux, windows or macOS computer to sleep",
		// Only the command line : sol.json is loaded by Configuration, not by argweave
		Providers:          []argweave.ProviderKind{argweave.PROVIDER_FLAGS},
		DisablePrintConfig: true,
		// LegacyFlags : "-config" and "-verbose" (single dash) were accepted by previous releases
		PreParse: argweave.ChainPreParse(expandCommandAliases, preparse.LegacyFlags),
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return argweave.OS_EXIT_INTERNAL_ERROR, true
	}

	command, err := parser.Parse(args)
	if err != nil {
		fmt.Fprintf(stderr, "%v\nUse --help to list the available options\n", err)
		return argweave.OS_EXIT_OPTIONS_IN_ERROR, true
	}

	_, options.releaseConsoleGiven = parser.Sources()[flagReleaseConsole]

	switch command {
	case argweave.COMMAND_HELP:
		fmt.Fprintln(stdout, parser.GenerateHelp())
		return argweave.OS_EXIT_OK, true
	case argweave.COMMAND_VERSION:
		// Not parser.Version(), which has neither the git commit nor its date
		fmt.Fprintln(stdout, "Version:", Version.String())
		return argweave.OS_EXIT_OK, true
	}
	return argweave.OS_EXIT_OK, false
}
