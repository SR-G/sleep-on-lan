package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

type Configuration struct {
	Listeners                  []string // what is read from the sol.json configuration file
	LogLevel                   string
	BroadcastIP                string
	ExitIfAnyPortIsAlreadyUsed bool
	Commands                   []CommandConfiguration // the various defined commands. Will be enhanded with default operation if empty from configuration
	Auth                       AuthConfiguration      // optional
	HTTPOutput                 string
	AvoidDualUDPSending        AvoidDualUDPSendingConfiguration
	DelayBeforeCommands        DelayBeforeCommandsConfiguration

	listenersConfiguration []ListenerConfiguration // converted once parsed from Listeners (= internal representation, not an external configuration)
}

// Duration is a time.Duration written as a string ("100ms") in the JSON configuration
type Duration struct {
	time.Duration
}

func (d Duration) MarshalText() ([]byte, error) {
	return []byte(d.String()), nil
}

// UnmarshalText never fails, as an invalid delay must not prevent the daemon from starting
func (d *Duration) UnmarshalText(text []byte) error {
	delay, err := time.ParseDuration(string(text))
	if err != nil {
		logger.Warningf("Invalid delay [%s] in configuration, no delay will be applied", colorer.Yellow(string(text)))
	}
	d.Duration = delay
	return nil
}

type AvoidDualUDPSendingConfiguration struct {
	Active bool     `json:"Active"`
	Delay  Duration `json:"Delay"`
}

type DelayBeforeCommandsConfiguration struct {
	Active bool     `json:"Active"`
	Delay  Duration `json:"Delay"`
}

type AuthConfiguration struct {
	Login    string `json:"Login"`
	Password string `json:"Password"`
}

func (a AuthConfiguration) isEmpty() bool {
	return a.Login == "" && a.Password == ""
}

// String hides the password (same length) whenever the configuration is logged
func (a AuthConfiguration) String() string {
	return "{Login:" + a.Login + " Password:" + strings.Repeat("*", len(a.Password)) + "}"
}

type CommandConfiguration struct {
	Operation   string `json:"Operation"`
	Command     string `json:"Command"`
	IsDefault   bool   `json:"Default"`
	CommandType string `json:"Type"`
}

type ListenerConfiguration struct {
	active bool
	port   int
	nature string
}

func (conf *Configuration) InitDefaultConfiguration() {
	conf.Listeners = []string{LISTENER_UDP + ":" + strconv.Itoa(DEFAULT_PORT_UDP), LISTENER_HTTP + ":" + strconv.Itoa(DEFAULT_PORT_HTTP)}
	conf.LogLevel = "INFO"
	conf.BroadcastIP = "192.168.255.255"
	conf.HTTPOutput = "XML"
	conf.ExitIfAnyPortIsAlreadyUsed = false
	conf.AvoidDualUDPSending = AvoidDualUDPSendingConfiguration{Active: false, Delay: Duration{100 * time.Millisecond}}
	conf.DelayBeforeCommands = DelayBeforeCommandsConfiguration{Active: true, Delay: Duration{500 * time.Millisecond}}
	// default commands are registered on Parse() method, depending on the current operating system
}

func (conf *Configuration) Load(configurationFileName string) error {
	if configurationFileName != "" {
		if _, err := os.Stat(configurationFileName); err == nil {
			logger.Infof("Configuration file found under [" + colorer.Green(configurationFileName) + "], now reading content")
			file, _ := os.Open(configurationFileName)
			decoder := json.NewDecoder(file)
			decoder.DisallowUnknownFields()
			err := decoder.Decode(&conf)
			if err != nil {
				return err
			}
		} else {
			logger.Infof("No external configuration file found under [" + colorer.Red(configurationFileName) + "], will use default values")
		}
	}
	return nil
}

func (conf *Configuration) RefineLogger() error {
	// Gestion logs
	switch conf.LogLevel {
	case "NONE", "OFF":
		logger.SetLogLevel(LevelOff)
	case "DEBUG":
		logger.SetLogLevel(slog.LevelDebug)
	case "INFO":
		logger.SetLogLevel(slog.LevelInfo)
	case "WARN", "WARNING":
		logger.SetLogLevel(slog.LevelWarn)
	case "ERROR":
		logger.SetLogLevel(slog.LevelError)
	default:
		logger.Errorf("unrecognized log level[" + colorer.Red(conf.LogLevel) + "], allowed are NONE or OFF, DEBUG, INFO, WARN or WARNING, ERROR")
		return errors.New("unknown log level")
	}
	return nil
}

func (conf *Configuration) Parse() error {
	// Convert activated ports
	for _, s := range conf.Listeners {
		var splitted = strings.Split(s, ":")
		var key = splitted[0]
		var listenerConfiguration = new(ListenerConfiguration)
		listenerConfiguration.active = true
		// port stays at 0 when missing or invalid, and is then replaced by the default one of the listener
		if len(splitted) == 2 && splitted[1] != "" {
			port, err := strconv.Atoi(splitted[1])
			if err != nil {
				logger.Warningf("Invalid port in listener [%s], will use the default port", colorer.Yellow(s))
			} else {
				listenerConfiguration.port = port
			}
		}
		if strings.EqualFold(key, LISTENER_UDP) {
			listenerConfiguration.nature = LISTENER_UDP
			if listenerConfiguration.port == 0 {
				listenerConfiguration.port = DEFAULT_PORT_UDP
			}
			conf.listenersConfiguration = append(conf.listenersConfiguration, *listenerConfiguration)
		} else if strings.EqualFold(key, LISTENER_HTTP) {
			listenerConfiguration.nature = LISTENER_HTTP
			if listenerConfiguration.port == 0 {
				listenerConfiguration.port = DEFAULT_PORT_HTTP
			}
			conf.listenersConfiguration = append(conf.listenersConfiguration, *listenerConfiguration)
		} else {
			logger.Errorf("Unknown listener type [" + colorer.Red(key) + "], valid values are : " + LISTENER_UDP + ", " + LISTENER_HTTP)
		}
	}
	logger.Debugf("Configuration loaded : %+v", conf)

	// If only one command, then force default, and if no commands are found, inject default ones
	var nbCommands = len(conf.Commands)
	if nbCommands == 0 || conf.Commands == nil {
		conf.RegisterDefaultCommand()
	} else if nbCommands == 1 {
		if !conf.Commands[0].IsDefault {
			logger.Warningf("Only one command found in configuration, [" + colorer.Yellow(conf.Commands[0].Operation) + "], and this command is not set as default : forcing default")
			conf.Commands[0].IsDefault = true
		}
	} else {
		defaultFound := false
		for _, command := range conf.Commands {
			if command.IsDefault {
				defaultFound = true
			}
		}
		if !defaultFound {
			logger.Errorf("Multiple commands found in configuration [" + strconv.Itoa(len(conf.Commands)) + "] but none of them is defined as default, please review your configuration")
		}
	}

	// Set type to external if not provided
	for idx := range conf.Commands {
		command := &conf.Commands[idx]
		if command.CommandType == "" {
			logger.Warningf("Forcing type to [EXTERNAL] for command [" + colorer.Yellow(command.Operation) + "]")
			command.CommandType = COMMAND_TYPE_EXTERNAL
		}
	}

	// Reject commands with improper types
	improperCommandTypesFound := false
	for idx := range conf.Commands {
		command := &conf.Commands[idx]
		if command.CommandType != COMMAND_TYPE_EXTERNAL && command.CommandType != COMMAND_TYPE_INTERNAL_DLL {
			logger.Errorf("Command [" + colorer.Green(command.Operation) + "] is configured with an improper type [" + colorer.Red(command.CommandType) + "] (only '" + colorer.Green(COMMAND_TYPE_INTERNAL_DLL) + "' or '" + colorer.Green(COMMAND_TYPE_EXTERNAL) + "' are allowed)")
			improperCommandTypesFound = true
		}
	}
	if improperCommandTypesFound {
		return errors.New("some improper command types defined")
	}

	// Stop policy
	if conf.ExitIfAnyPortIsAlreadyUsed {
		logger.Infof("Daemon will stop if any listener can't be started (per `ExitIfAnyPortIsAlreadyUsed` configuration)")
	} else {
		logger.Debugf("Daemon won't stop even if one listener can't be started (per `ExitIfAnyPortIsAlreadyUsed` configuration)")
	}

	// Avoid dual UDP sending
	if conf.AvoidDualUDPSending.Active {
		logger.Infof("Avoid dual UDP sending enabled, delay is [" + colorer.Green(conf.AvoidDualUDPSending.Delay) + "]")
	} else {
		logger.Debugf("Avoid dual UDP sending not enabled")
	}

	// Delay Before Commands
	if conf.DelayBeforeCommands.Active {
		logger.Infof("Extra delay before commands is activated, delay is [" + colorer.Green(conf.DelayBeforeCommands.Delay) + "]")
	} else {
		logger.Debugf("Extra delay before commands not activated")
	}

	return nil
}
