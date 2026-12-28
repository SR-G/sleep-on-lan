package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SR-G/argweave"
	"github.com/SR-G/sul"
	"github.com/labstack/gommon/color"
	"github.com/mattn/go-colorable"
)

var configuration = Configuration{}
var configurationFileName = "sol.json"
var commandLineOptions CommandLineOptions
var exit chan bool
var colorer *color.Color

// Version number and label are injected in the sul package from the Makefile ("dev" otherwise), commit and timestamp come from the VCS information embedded by the go toolchain
var Version = sul.NewVersion("sleep-on-lan")

func ExitDaemon(s string) {
	if s == "" {
		logger.Infof("Stopping daemon ...")
	} else {
		logger.Infof("Stopping daemon, %s", s)
	}
	exit <- true
}

func init() {
	// Colors : logs are written on stderr, so they are only colored if stderr is a real console
	// (color.New() checks stdout, and SetOutput() only disables the colors, hence the Enable() before)
	colorer = color.New()
	colorer.Enable()
	colorer.SetOutput(colorable.NewColorableStderr())

	// Init channel allowing to exit when listeners can't be started
	exit = make(chan bool)
}

// Sub-command : generate JSON blank configuration (init)
func executeCommandGenerateConfiguration() {
	// Prepare new default configuration and associated bytes
	c := Configuration{}
	c.InitDefaultConfiguration()
	c.Parse()

	b, err := json.MarshalIndent(c, "", "    ")
	if err != nil {
		logger.Errorf("Can't create JSON content for default content : %v", err)
	} else {
		// Check which configuration file to use (either from --config, either sol.json file alongside the binary, either default values)
		if commandLineOptions.ConfigurationFileName == "" {
			// Write bytes on console (default behavior when -c is not used), on stdout and not stderr, hence the dedicated color.New()
			fmt.Println("Example of possible default configuration (to be stored alongside sol binary in a filename like [" + color.New().Green("sol.json") + "])")
			fmt.Print(string(b))
		} else {
			// Write bytes on disk (if possible)
			if _, err := os.Stat(commandLineOptions.ConfigurationFileName); err == nil {
				logger.Errorf("Can't generate default JSON configuration info [" + colorer.Red(commandLineOptions.ConfigurationFileName) + "] : file already exist")
			} else {
				logger.Debugf("Writing default JSON configuration into [" + colorer.Green(commandLineOptions.ConfigurationFileName) + "]")

				file, err := os.OpenFile(commandLineOptions.ConfigurationFileName, os.O_WRONLY|os.O_TRUNC|os.O_CREATE, 0666)
				if err != nil {
					logger.Errorf("Can't write file [%s] : %v", colorer.Red(commandLineOptions.ConfigurationFileName), err)
					return
				}
				defer file.Close()

				// Create blank configuration (with default values) and write bytes to file
				bytesWritten, err := file.Write(b)
				if err != nil {
					logger.Errorf("Can't write JSON content into [%s] : %v", colorer.Red(commandLineOptions.ConfigurationFileName), err)
				} else {
					logger.Debugf("Bytes written : " + strconv.Itoa(bytesWritten))
				}
			}
		}
	}
}

type PossibleConfigurationFilename struct {
	Path    string
	Comment string
}

func determineConfigurationFileName() string {
	var fullConfigurationFileName string
	dir, _ := filepath.Abs(filepath.Dir(os.Args[0]))

	// List of all possibilities for configuration : first found one will be taken in account
	var possibleConfigurationFileNames []PossibleConfigurationFilename
	if commandLineOptions.ConfigurationFileName != "" {
		logger.Infof("Configuration filename provided through --config parameter [" + colorer.Green(commandLineOptions.ConfigurationFileName) + "]")
		possibleConfigurationFileNames = append(possibleConfigurationFileNames, PossibleConfigurationFilename{commandLineOptions.ConfigurationFileName, "configuration filename provided through --config parameter"})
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
		logger.Infof("No configuration file found on disk, will use default values")
	}

	return fullConfigurationFileName
}

func startDaemon() int {
	// Check which configuration file to use (either from --config, either sol.json file alongside the binary, either default values)
	fullConfigurationFileName := determineConfigurationFileName()

	// Loads configuration, and continue only if all configuration entries are OK
	configurationOk := true
	configurationError := ""
	configuration.InitDefaultConfiguration()
	if err := configuration.Load(fullConfigurationFileName); err != nil {
		configurationOk = false
		configurationError = err.Error()
	}
	if err := configuration.RefineLogger(); err != nil {
		configurationOk = false
		configurationError = err.Error()
	}
	if err := configuration.Parse(); err != nil {
		configurationOk = false
		configurationError = err.Error()
	}

	// Yes this has to be done a second time, to override what may have been defined in JSON configuration
	if commandLineOptions.Verbose {
		logger.SetLogLevel(slog.LevelDebug)
	}

	if !configurationOk {
		logger.Errorf("Stopping daemon due to configuration errors : " + colorer.Red(configurationError))
		return argweave.OS_EXIT_OPTIONS_IN_ERROR
	} else {
		logger.Infof("Application [" + colorer.Green(Version.ApplicationName) + "], version [" + colorer.Green(Version.GetVersion()) + "], compilation timestamp [" + colorer.Green(Version.CompilationTimestamp) + "], git commit [" + colorer.Green(Version.Commit) + "]")

		// Display found IP/MAC
		logger.Infof("Now starting sleep-on-lan, hardware IP/mac addresses are : ")
		for key, value := range LocalNetworkMap() {
			logger.Infof(" - local IP adress [" + colorer.Green(key) + "], mac [" + colorer.Green(value) + "], reversed mac [" + colorer.Green(ReverseMacAddress(value)) + "]")
		}

		// Display commands found in configuration
		logger.Infof("Available commands are : ")
		for _, command := range configuration.Commands {
			if command.Command == "" {
				logger.Infof(" - operation [" + colorer.Green(command.Operation) + "], default [" + colorer.Green(strconv.FormatBool(command.IsDefault)) + "], type [" + colorer.Green(command.CommandType) + "]")
			} else {
				logger.Infof(" - operation [" + colorer.Green(command.Operation) + "], command [" + colorer.Green(command.Command) + "], default [" + colorer.Green(strconv.FormatBool(command.IsDefault)) + "], type [" + colorer.Green(command.CommandType) + "]")
			}
		}

		// Starts listeners, per configuration
		for _, listenerConfiguration := range configuration.listenersConfiguration {
			if listenerConfiguration.active {
				if strings.EqualFold(listenerConfiguration.nature, LISTENER_UDP) {
					go ListenUDP(listenerConfiguration.port)
				} else if strings.EqualFold(listenerConfiguration.nature, LISTENER_HTTP) {
					go ListenHTTP(listenerConfiguration.port)
				}
			}
		}

		// Blocks forever ... excepted if there are some start errors (depending on configuration)
		<-exit
		return argweave.OS_EXIT_OK
	}
}

func main() {
	if exitCode, done := parseCommandLine(os.Args[1:], &commandLineOptions, os.Stdout, os.Stderr); done {
		os.Exit(exitCode)
	}

	// Pre-init logger (if --verbose is activated)
	if commandLineOptions.Verbose {
		logger.SetLogLevel(slog.LevelDebug)
	}

	// Handling subcommands, if any
	if commandLineOptions.Action == COMMAND_GENERATE_CONFIGURATION {
		executeCommandGenerateConfiguration()
		os.Exit(argweave.OS_EXIT_OK)
	} else {
		os.Exit(startDaemon())
	}
}
