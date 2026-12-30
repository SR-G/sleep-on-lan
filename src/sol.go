package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/SR-G/argweave"
	"github.com/SR-G/sul"
	"github.com/labstack/gommon/color"
	"github.com/mattn/go-colorable"
)

const configurationFileName = "sol.json"

var colorer *color.Color

// Version number and label are injected in the sul package from the Makefile ("dev" otherwise), commit and timestamp come from the VCS information embedded by the go toolchain
var Version = sul.NewVersion("sleep-on-lan")

func init() {
	// Colors : logs are written on stderr, so they are only colored if stderr is a real console
	// (color.New() checks stdout, and SetOutput() only disables the colors, hence the Enable() before)
	colorer = color.New()
	colorer.Enable()
	colorer.SetOutput(colorable.NewColorableStderr())
}

// generateConfiguration returns the default configuration, with a random key and the current identifier of this host, which is thus frozen.
// The key is not part of the default values, as nobody would know the one of a daemon started without configuration file
func generateConfiguration() ([]byte, error) {
	c := Configuration{}
	c.InitDefaultConfiguration()
	c.ApplyDefaults()
	c.Auth.Key = generateKey()
	c.Id = localIdentity("").Id
	return json.MarshalIndent(c, "", "    ")
}

// Sub-command : generate JSON blank configuration (init)
func executeCommandGenerateConfiguration(options CommandLineOptions) int {
	b, err := generateConfiguration()
	if err != nil {
		logger.Errorf("Can't create JSON content for default content : %v", err)
	} else {
		// Check which configuration file to use (either from --config, either sol.json file alongside the binary, either default values)
		if options.ConfigurationFileName == "" {
			// Write bytes on console (default behavior when -c is not used), on stdout and not stderr, hence the dedicated color.New()
			fmt.Println("Example of possible default configuration (to be stored alongside sol binary in a filename like [" + color.New().Green("sol.json") + "])")
			fmt.Print(string(b))
		} else {
			// Write bytes on disk (if possible)
			if _, err := os.Stat(options.ConfigurationFileName); err == nil {
				logger.Errorf("Can't generate default JSON configuration info [" + colorer.Red(options.ConfigurationFileName) + "] : file already exist")
			} else {
				logger.Debugf("Writing default JSON configuration into [" + colorer.Green(options.ConfigurationFileName) + "]")

				// Only readable by its owner, as it contains the key
				file, err := os.OpenFile(options.ConfigurationFileName, os.O_WRONLY|os.O_TRUNC|os.O_CREATE, 0600)
				if err != nil {
					logger.Errorf("Can't write file [%s] : %v", colorer.Red(options.ConfigurationFileName), err)
					return argweave.OS_EXIT_INTERNAL_ERROR
				}
				defer file.Close()

				// Create blank configuration (with default values) and write bytes to file
				bytesWritten, err := file.Write(b)
				if err != nil {
					logger.Errorf("Can't write JSON content into [%s] : %v", colorer.Red(options.ConfigurationFileName), err)
					return argweave.OS_EXIT_INTERNAL_ERROR
				} else {
					logger.Debugf("Bytes written : " + strconv.Itoa(bytesWritten))
				}
			}
		}
	}

	return argweave.OS_EXIT_OK
}

type PossibleConfigurationFilename struct {
	Path    string
	Comment string
}

func determineConfigurationFileName(options CommandLineOptions) (string, error) {
	var fullConfigurationFileName string
	dir, _ := filepath.Abs(filepath.Dir(os.Args[0]))

	// List of all possibilities for configuration : first found one will be taken in account
	var possibleConfigurationFileNames []PossibleConfigurationFilename
	if options.ConfigurationFileName != "" {
		if _, err := os.Stat(options.ConfigurationFileName); err == nil {
			logger.Infof("Configuration filename provided through --config parameter [" + colorer.Green(options.ConfigurationFileName) + "]")
			possibleConfigurationFileNames = append(possibleConfigurationFileNames, PossibleConfigurationFilename{options.ConfigurationFileName, "configuration filename provided through --config parameter"})
		} else {
			logger.Errorf("Configuration filename provided through --config parameter [" + colorer.Red(options.ConfigurationFileName) + "] not found on disk")
			return "", err
		}
	}
	possibleConfigurationFileNames = append(possibleConfigurationFileNames, RegisterPossibleConfigurationFileNames()...)
	possibleConfigurationFileNames = append(possibleConfigurationFileNames, PossibleConfigurationFilename{dir + string(os.PathSeparator) + configurationFileName, "configuration file stored alongisde SleepOnLan binary"}) // alongside binary

	for _, possibleConfigurationFilename := range possibleConfigurationFileNames {
		if _, err := os.Stat(possibleConfigurationFilename.Path); err == nil {
			logger.Debugf("Will use configuration [" + colorer.Green(possibleConfigurationFilename.Path) + "] (" + possibleConfigurationFilename.Comment + ")")
			fullConfigurationFileName = possibleConfigurationFilename.Path
			break
		} else {
			logger.Debugf("Possible configuration file [" + colorer.Red(possibleConfigurationFilename.Path) + "] not found (" + possibleConfigurationFilename.Comment + ")")
		}
	}

	if fullConfigurationFileName == "" {
		logger.Infof("No valid configuration file found on disk, will use default values")
	}

	return fullConfigurationFileName, nil
}

// loadConfiguration also applies the configured log level, and logs the problems that don't prevent the daemon from starting.
// All errors found once the file has been read are returned together
func loadConfiguration(fileName string) (Configuration, error) {
	conf := Configuration{}
	conf.InitDefaultConfiguration()
	if err := conf.Load(fileName); err != nil {
		return conf, err
	}
	logLevelErr := conf.RefineLogger()
	conf.ApplyDefaults()
	problems, err := conf.Validate()
	for _, problem := range problems {
		logger.Errorf("Configuration problem (program will however continue) : %s", colorer.Red(problem))
	}
	return conf, errors.Join(logLevelErr, err)
}

func startDaemon(ctx context.Context, options CommandLineOptions) int {
	// Check which configuration file to use (either from --config, either sol.json file alongside the binary, either default values)
	fullConfigurationFileName, err := determineConfigurationFileName(options)
	if err != nil {
		// One line per log, whereas joined errors are separated by line breaks
		logger.Criticalf("Stopping daemon due to wrong or inaccessible configuration file : %s", colorer.Red(strings.ReplaceAll(err.Error(), "\n", " ; ")))
		return argweave.OS_EXIT_OPTIONS_IN_ERROR
	}

	conf, err := loadConfiguration(fullConfigurationFileName)

	// Yes this has to be done a second time, to override what may have been defined in JSON configuration
	if options.Verbose {
		logger.SetLogLevel(slog.LevelDebug)
	}

	if err != nil {
		// One line per log, whereas joined errors are separated by line breaks
		logger.Criticalf("Stopping daemon due to configuration errors : %s", colorer.Red(strings.ReplaceAll(err.Error(), "\n", " ; ")))
		return argweave.OS_EXIT_OPTIONS_IN_ERROR
	}

	// Where the self-signed certificate is stored
	conf.directory, _ = filepath.Abs(filepath.Dir(cmp.Or(fullConfigurationFileName, os.Args[0])))

	conf.logSettings()

	logger.Infof("Application [" + colorer.Green(Version.ApplicationName) + "], version [" + colorer.Green(Version.GetVersion()) + "], compilation timestamp [" + colorer.Green(Version.CompilationTimestamp) + "], git commit [" + colorer.Green(Version.Commit) + "]")

	// Display found IP/MAC
	logger.Infof("Now starting sleep-on-lan, hardware IP/mac addresses are : ")
	for _, address := range LocalAddresses() {
		logger.Infof(" - local IP address [%s], mac [%s], reversed mac [%s], interface [%s], version [%s], scope [%s], kind [%s], running [%s], main [%s]",
			colorer.Green(address.Network), colorer.Green(cmp.Or(address.MacAddress, "none")), colorer.Green(cmp.Or(ReverseMacAddress(address.MacAddress), "none")), colorer.Green(address.Interface),
			colorer.Green(address.Version()), colorer.Green(address.Scope()), colorer.Green(address.Kind), colorer.Green(address.Running), colorer.Green(address.Main))
	}

	// Display commands found in configuration
	logger.Infof("Available commands are : ")
	for _, command := range conf.Commands {
		if command.Command == "" {
			logger.Infof(" - operation [" + colorer.Green(command.Operation) + "], default [" + colorer.Green(strconv.FormatBool(command.IsDefault)) + "], type [" + colorer.Green(command.CommandType) + "]")
		} else {
			logger.Infof(" - operation [" + colorer.Green(command.Operation) + "], command [" + colorer.Green(command.Command) + "], default [" + colorer.Green(strconv.FormatBool(command.IsDefault)) + "], type [" + colorer.Green(command.CommandType) + "]")
		}
	}

	if err := NewDaemon(conf, platformRunner{}).Run(ctx); err != nil {
		logger.Criticalf("Daemon stopped (per `ExitIfAnyPortIsAlreadyUsed` configuration), %s", colorer.Red(err.Error()))
		return argweave.OS_EXIT_INTERNAL_ERROR
	}
	return argweave.OS_EXIT_OK
}

func main() {
	var options CommandLineOptions
	if exitCode, done := parseCommandLine(os.Args[1:], &options, os.Stdout, os.Stderr); done {
		os.Exit(exitCode)
	}

	// Pre-init logger (if --verbose is activated)
	if options.Verbose {
		logger.SetLogLevel(slog.LevelDebug)
	}

	// Handling subcommands, if any
	if options.Action == COMMAND_GENERATE_CONFIGURATION {
		os.Exit(executeCommandGenerateConfiguration(options))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// Once the daemon is stopping, a second signal kills it immediately
	context.AfterFunc(ctx, stop)
	os.Exit(startDaemon(ctx, options))
}
