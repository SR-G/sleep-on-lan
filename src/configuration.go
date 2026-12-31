package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Configuration struct {
	Id                         string   // identifier of the host for the clients, computed if empty
	Listeners                  []string // what is read from the sol.json configuration file
	LogLevel                   string
	BroadcastIP                string // empty for the broadcast addresses of all local networks
	ExitIfAnyPortIsAlreadyUsed bool
	Commands                   []CommandConfiguration // the various defined commands. Will be enhanded with default operation if empty from configuration
	Auth                       AuthConfiguration      // optional
	HTTPOutput                 string
	AvoidDualUDPSending        AvoidDualUDPSendingConfiguration
	DelayBeforeCommands        DelayBeforeCommandsConfiguration
	Discovery                  DiscoveryConfiguration
	TLS                        TLSConfiguration // only used by the HTTPS listeners

	listenersConfiguration []ListenerConfiguration // converted from Listeners by ApplyDefaults (= internal representation, not an external configuration)
	directory              string                  // folder of the configuration file (or of the binary), empty if nothing must be written on disk
}

// Duration is a time.Duration written as a string ("100ms") in the JSON configuration
type Duration struct {
	time.Duration
	invalid *string // rejected value, nil if there is none. Reported by Validate
}

func (d Duration) MarshalText() ([]byte, error) {
	return []byte(d.String()), nil
}

// UnmarshalText never fails, as an invalid delay must not prevent the daemon from starting :
// the current (default) value is then kept, and the problem is reported by Validate
func (d *Duration) UnmarshalText(text []byte) error {
	value := string(text)
	delay, err := time.ParseDuration(value)
	if err != nil || delay < 0 {
		d.invalid = &value
		return nil
	}
	*d = Duration{Duration: delay}
	return nil
}

// problem describes the rejected value of the given configuration field, or is empty if there is none
func (d Duration) problem(field string) string {
	if d.invalid == nil {
		return ""
	}
	return fmt.Sprintf("invalid delay [%s] in [%s], the default delay [%s] is used instead", *d.invalid, field, d)
}

type AvoidDualUDPSendingConfiguration struct {
	Active bool     `json:"Active"`
	Delay  Duration `json:"Delay"`
}

type DelayBeforeCommandsConfiguration struct {
	Active bool     `json:"Active"`
	Delay  Duration `json:"Delay"`
}

type DiscoveryConfiguration struct {
	Active bool `json:"Active"`
}

// TLSConfiguration : the self-signed authority of the daemon is used if both files are empty
type TLSConfiguration struct {
	CertFile string `json:"CertFile"` // PEM format, with the intermediate certificates
	KeyFile  string `json:"KeyFile"`
}

func (t TLSConfiguration) isComplete() bool { return (t.CertFile == "") == (t.KeyFile == "") }

// AuthConfiguration : if both a login / password and a key are defined, any of them is accepted
type AuthConfiguration struct {
	Login    string `json:"Login"`
	Password string `json:"Password"`
	Key      string `json:"Key"` // expected in the "Authorization: Bearer <key>" header
}

func (a AuthConfiguration) hasBasic() bool { return a.Login != "" || a.Password != "" }

func (a AuthConfiguration) hasKey() bool { return a.Key != "" }

func (a AuthConfiguration) isEmpty() bool { return !a.hasBasic() && !a.hasKey() }

// modes describes the accepted authentications, without any secret
func (a AuthConfiguration) modes() []string {
	switch {
	case a.hasBasic() && a.hasKey():
		return []string{AUTH_MODE_BASIC, AUTH_MODE_KEY}
	case a.hasBasic():
		return []string{AUTH_MODE_BASIC}
	case a.hasKey():
		return []string{AUTH_MODE_KEY}
	}
	return []string{AUTH_MODE_NONE}
}

// String hides the password and the key (same length) whenever the configuration is logged
func (a AuthConfiguration) String() string {
	result := "{Login:" + a.Login + " Password:" + HidePassword(a.Password)
	if a.hasKey() {
		result += " Key:" + HidePassword(a.Key)
	}
	return result + "}"
}

// Upper case, lower case and digits, without the characters that look alike (0/O, 1/I/l)
const keyAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// generateKey returns a random key (93 bits), short enough to be typed by hand
func generateKey() string {
	key := make([]byte, 16)
	for i := range key {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(keyAlphabet)))) // never fails with rand.Reader
		key[i] = keyAlphabet[n.Int64()]
	}
	return string(key)
}

type CommandConfiguration struct {
	Operation   string `json:"Operation"`
	Command     string `json:"Command"`
	IsDefault   bool   `json:"Default"`
	CommandType string `json:"Type"`
	Sensitive   bool   `json:"Sensitive"` // only informs the clients, which should ask for a confirmation
	Comment     string `json:"Comment"`   // only informs the clients
}

type ListenerConfiguration struct {
	active bool
	port   int
	nature string
}

func (conf *Configuration) InitDefaultConfiguration() {
	conf.Listeners = []string{LISTENER_UDP + ":" + strconv.Itoa(DEFAULT_PORT_UDP), LISTENER_HTTP + ":" + strconv.Itoa(DEFAULT_PORT_HTTP)}
	conf.LogLevel = "INFO"
	conf.HTTPOutput = "XML"
	conf.ExitIfAnyPortIsAlreadyUsed = false
	conf.AvoidDualUDPSending = AvoidDualUDPSendingConfiguration{Active: false, Delay: Duration{Duration: 100 * time.Millisecond}}
	conf.DelayBeforeCommands = DelayBeforeCommandsConfiguration{Active: true, Delay: Duration{Duration: 500 * time.Millisecond}}
	// default commands are registered by ApplyDefaults(), depending on the current operating system
}

// Load reads the configuration file over the current values, which are kept if there is no file
func (conf *Configuration) Load(configurationFileName string) error {
	if configurationFileName == "" {
		return nil
	}
	content, err := os.ReadFile(configurationFileName)
	if errors.Is(err, fs.ErrNotExist) {
		logger.Infof("No external configuration file found under [%s], will use default values", colorer.Red(configurationFileName))
		return nil
	}
	if err != nil {
		return err // contains the file name and the reason (missing rights, for example)
	}
	logger.Infof("Configuration file found under [%s], now reading content", colorer.Green(configurationFileName))
	// Some Windows editors add an invisible UTF-8 mark (BOM) at the beginning, which is not allowed in JSON
	decoder := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(content, []byte("\uFEFF"))))
	decoder.DisallowUnknownFields()
	return decoder.Decode(conf)
}

func (conf *Configuration) RefineLogger() error {
	// Gestion logs
	switch strings.ToUpper(conf.LogLevel) {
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
		return fmt.Errorf("unknown log level [%s], allowed are NONE or OFF, DEBUG, INFO, WARN or WARNING, ERROR", conf.LogLevel)
	}
	return nil
}

// parseListener converts "<type>[:<port>]". An unknown type gives an inactive listener.
// A missing or invalid port is replaced by the default one, the error being only returned if it is invalid
func parseListener(s string) (ListenerConfiguration, error) {
	nature, port, _ := strings.Cut(s, ":")
	var listener ListenerConfiguration
	switch {
	case strings.EqualFold(nature, LISTENER_UDP):
		listener = ListenerConfiguration{active: true, nature: LISTENER_UDP, port: DEFAULT_PORT_UDP}
	case strings.EqualFold(nature, LISTENER_HTTP):
		listener = ListenerConfiguration{active: true, nature: LISTENER_HTTP, port: DEFAULT_PORT_HTTP}
	case strings.EqualFold(nature, LISTENER_HTTPS):
		listener = ListenerConfiguration{active: true, nature: LISTENER_HTTPS, port: DEFAULT_PORT_HTTPS}
	default:
		return listener, fmt.Errorf("unknown type in listener [%s], it is ignored (valid types are %s, %s, %s)", s, LISTENER_UDP, LISTENER_HTTP, LISTENER_HTTPS)
	}
	if port == "" {
		return listener, nil
	}
	value, err := strconv.Atoi(port)
	if err != nil || value < 1 || value > 65535 {
		return listener, fmt.Errorf("invalid port in listener [%s], the default port [%d] is used instead", s, listener.port)
	}
	listener.port = value
	return listener, nil
}

// findListener returns the first active listener of this type
func (conf *Configuration) findListener(nature string) (ListenerConfiguration, bool) {
	idx := slices.IndexFunc(conf.listenersConfiguration, func(l ListenerConfiguration) bool { return l.active && l.nature == nature })
	if idx < 0 {
		return ListenerConfiguration{}, false
	}
	return conf.listenersConfiguration[idx], true
}

// resolvePath makes a path of the configuration relative to the configuration file, as services may be started from any folder
func (conf *Configuration) resolvePath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(conf.directory, path)
}

// ApplyDefaults completes what has been loaded : listeners, default commands (if there are none), default command and types.
// It never fails, what can't be completed is reported by Validate
func (conf *Configuration) ApplyDefaults() {
	conf.listenersConfiguration = nil
	for _, s := range conf.Listeners {
		if listener, _ := parseListener(s); listener.active {
			conf.listenersConfiguration = append(conf.listenersConfiguration, listener)
		}
	}

	if len(conf.Commands) == 0 {
		conf.RegisterDefaultCommand()
	} else if len(conf.Commands) == 1 && !conf.Commands[0].IsDefault {
		logger.Warningf("Only one command found in configuration, [%s], and this command is not set as default : forcing default", colorer.Yellow(conf.Commands[0].Operation))
		conf.Commands[0].IsDefault = true
	}

	for idx := range conf.Commands {
		command := &conf.Commands[idx]
		if command.CommandType == "" {
			logger.Warningf("Forcing type to [EXTERNAL] for command [%s]", colorer.Yellow(command.Operation))
			command.CommandType = COMMAND_TYPE_EXTERNAL
		}
	}
}

// Validate checks the configuration without changing it, once ApplyDefaults has been called.
// problems have to be reported but must not prevent the daemon from starting, as it may already be running
// with such a configuration. err contains all the errors that do prevent it
func (conf *Configuration) Validate() (problems []string, err error) {
	for _, s := range conf.Listeners {
		if _, err := parseListener(s); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(conf.listenersConfiguration) == 0 {
		problems = append(problems, "no valid listener, nothing can trigger the commands")
	}

	if conf.Id != "" && !validId.MatchString(conf.Id) {
		problems = append(problems, fmt.Sprintf("invalid identifier [%s] (at most %d letters, digits, '-' or '_', not starting with '-' or '_'), the computed one is used instead", conf.Id, MAX_ID_LENGTH))
	}

	for _, problem := range []string{
		conf.AvoidDualUDPSending.Delay.problem("AvoidDualUDPSending"),
		conf.DelayBeforeCommands.Delay.problem("DelayBeforeCommands"),
	} {
		if problem != "" {
			problems = append(problems, problem)
		}
	}

	if conf.HTTPOutput != "" && !strings.EqualFold(conf.HTTPOutput, "XML") && !strings.EqualFold(conf.HTTPOutput, "JSON") {
		problems = append(problems, fmt.Sprintf("unknown output [%s] in [HTTPOutput], XML is used instead (allowed are XML, JSON)", conf.HTTPOutput))
	}

	if strings.ContainsFunc(conf.Auth.Key, unicode.IsSpace) {
		problems = append(problems, "the authentication key contains spaces, requests using it may be refused")
	}

	if !conf.TLS.isComplete() {
		problems = append(problems, "only one of [CertFile] and [KeyFile] is defined in [TLS], HTTPS won't be available")
	}

	_, http := conf.findListener(LISTENER_HTTP)
	_, https := conf.findListener(LISTENER_HTTPS)
	if http || https {
		// Operation names are only used by HTTP and HTTPS
		problems = append(problems, findOperationConflicts(conf.Commands)...)
	}
	if conf.Discovery.Active && !http {
		problems = append(problems, "discovery is active but there is no HTTP listener, the daemon won't be announced")
	}

	var defaults []string
	var errs []error
	for _, command := range conf.Commands {
		if command.IsDefault {
			defaults = append(defaults, command.Operation)
		}
		if command.CommandType == COMMAND_TYPE_EXTERNAL && command.Command == "" {
			// Each platform then uses its own fallback, whatever the name of the operation is
			problems = append(problems, fmt.Sprintf("operation [%s] has no [Command], it will put the computer to sleep", command.Operation))
		}
		switch command.CommandType {
		case COMMAND_TYPE_EXTERNAL, COMMAND_TYPE_INTERNAL_DLL:
		case COMMAND_TYPE_SHELL:
			// No fallback here, unlike external commands : it would put the computer to sleep by mistake
			if strings.TrimSpace(command.Command) == "" {
				errs = append(errs, fmt.Errorf("command [%s] has the type [%s] but no [Command]", command.Operation, command.CommandType))
			}
		default:
			errs = append(errs, fmt.Errorf("command [%s] has an improper type [%s] (only '%s', '%s' or '%s' are allowed)", command.Operation, command.CommandType, COMMAND_TYPE_INTERNAL_DLL, COMMAND_TYPE_EXTERNAL, COMMAND_TYPE_SHELL))
		}
	}
	if len(defaults) == 0 {
		problems = append(problems, fmt.Sprintf("none of the [%d] commands is defined as default, UDP packets won't trigger anything", len(conf.Commands)))
	} else if len(defaults) > 1 {
		problems = append(problems, fmt.Sprintf("several commands are defined as default [%s], only the first one is triggered by UDP packets", strings.Join(defaults, ", ")))
	}
	return problems, errors.Join(errs...)
}

// logSettings displays the settings that change how the daemon behaves
func (conf *Configuration) logSettings() {
	logger.Debugf("Configuration loaded : %+v", conf)

	if conf.ExitIfAnyPortIsAlreadyUsed {
		logger.Infof("Daemon will stop if any listener can't be started (per `ExitIfAnyPortIsAlreadyUsed` configuration)")
	} else {
		logger.Debugf("Daemon won't stop even if one listener can't be started (per `ExitIfAnyPortIsAlreadyUsed` configuration)")
	}

	if conf.AvoidDualUDPSending.Active {
		logger.Infof("Avoid dual UDP sending enabled, delay is [%s]", colorer.Green(conf.AvoidDualUDPSending.Delay))
	} else {
		logger.Debugf("Avoid dual UDP sending not enabled")
	}

	if conf.DelayBeforeCommands.Active {
		logger.Infof("Extra delay before commands is activated, delay is [%s]", colorer.Green(conf.DelayBeforeCommands.Delay))
	} else {
		logger.Debugf("Extra delay before commands not activated")
	}

	if conf.Discovery.Active {
		logger.Infof("Discovery is activated, the daemon will be announced on the local network")
	} else {
		logger.Infof("Discovery is not activated, the daemon won't be announced on the local network")
	}
}
