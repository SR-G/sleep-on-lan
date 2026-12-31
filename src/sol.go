package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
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

// Sub-command : generate JSON blank configuration (init), on the console or in the file given with --config.
// An existing file is never replaced
func executeCommandGenerateConfiguration(options CommandLineOptions) int {
	b, err := generateConfiguration()
	if err != nil {
		logger.Errorf("Can't create JSON content for default content : %v", err)
		return argweave.OS_EXIT_INTERNAL_ERROR
	}

	fileName := options.ConfigurationFileName
	if fileName == "" {
		// Write bytes on console (default behavior when -c is not used). Only the JSON is on stdout, so that it can be redirected to a file
		fmt.Fprintf(os.Stderr, "Example of possible default configuration (to be stored alongside sol binary in a filename like [%s])\n", colorer.Green(configurationFileName))
		fmt.Println(string(b))
		return argweave.OS_EXIT_OK
	}

	logger.Debugf("Writing default JSON configuration into [%s]", colorer.Green(fileName))
	// Only readable by its owner, as it contains the key
	file, err := os.OpenFile(fileName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, fs.ErrExist) {
		logger.Errorf("Can't generate default JSON configuration into [%s] : file already exists", colorer.Red(fileName))
		return argweave.OS_EXIT_INTERNAL_ERROR
	}
	if err != nil {
		logger.Errorf("Can't write file [%s] : %v", colorer.Red(fileName), err)
		return argweave.OS_EXIT_INTERNAL_ERROR
	}
	_, err = file.Write(b)
	if err := errors.Join(err, file.Close()); err != nil {
		logger.Errorf("Can't write JSON content into [%s] : %v", colorer.Red(fileName), err)
		return argweave.OS_EXIT_INTERNAL_ERROR
	}
	return argweave.OS_EXIT_OK
}

type PossibleConfigurationFilename struct {
	Path    string
	Comment string
}

// binaryFolders returns the folders where the binary is, the real one coming last. arg0 is how the program was called, and executable its real path
// (empty if unknown). They differ with a symbolic link, next to which the configuration may be stored too.
// Without any folder in arg0, the program was found through the PATH : arg0 would then designate the current folder, which is unrelated
func binaryFolders(arg0, executable string) []string {
	var folders []string
	if executable == "" || filepath.Base(arg0) != arg0 {
		if folder, err := filepath.Abs(filepath.Dir(arg0)); err == nil {
			folders = append(folders, folder)
		}
	}
	if folder := filepath.Dir(executable); executable != "" && !slices.Contains(folders, folder) {
		folders = append(folders, folder)
	}
	return folders
}

func currentBinaryFolders() []string {
	executable, err := os.Executable()
	if err != nil {
		logger.Debugf("Can't find the path of the binary : %v", err)
		executable = ""
	}
	return binaryFolders(os.Args[0], executable)
}

func determineConfigurationFileName(options CommandLineOptions) (string, error) {
	var fullConfigurationFileName string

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
	for _, folder := range currentBinaryFolders() {
		possibleConfigurationFileNames = append(possibleConfigurationFileNames, PossibleConfigurationFilename{filepath.Join(folder, configurationFileName), "configuration file stored alongside SleepOnLan binary"})
	}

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

	// Where the self-signed authority is stored
	if fullConfigurationFileName != "" {
		conf.directory, _ = filepath.Abs(filepath.Dir(fullConfigurationFileName))
	} else if folders := currentBinaryFolders(); len(folders) > 0 {
		// The real one, so that the authority does not depend on how the program is called
		conf.directory = folders[len(folders)-1]
	}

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
			logger.Infof(" - operation [%s], default [%s], type [%s]", colorer.Green(command.Operation), colorer.Green(command.IsDefault), colorer.Green(command.CommandType))
		} else {
			logger.Infof(" - operation [%s], command [%s], default [%s], type [%s]", colorer.Green(command.Operation), colorer.Green(command.Command), colorer.Green(command.IsDefault), colorer.Green(command.CommandType))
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
	if options.ReleaseConsole || !options.releaseConsoleGiven {
		releaseConsole(options.ReleaseConsole)
	}
	os.Exit(startDaemon(ctx, options))
}
