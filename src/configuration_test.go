package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestConfigurationDumpRedactsPassword(t *testing.T) {
	conf := &Configuration{Auth: AuthConfiguration{Login: "john", Password: "s3cret"}}
	dump := fmt.Sprintf("%+v", conf)
	if strings.Contains(dump, "s3cret") {
		t.Errorf("password found in dump: %s", dump)
	}
	if !strings.Contains(dump, "Auth:{Login:john Password:******}") {
		t.Errorf("redacted password not found in dump: %s", dump)
	}
}

func TestDurationFromJSON(t *testing.T) {
	const initial = 500 * time.Millisecond
	tests := []struct {
		json string
		want time.Duration
	}{
		{`{"Delay":"100ms"}`, 100 * time.Millisecond},
		{`{"Delay":"2s"}`, 2 * time.Second},
		{`{"Delay":"0s"}`, 0},
		{`{"Delay":""}`, initial}, // default value is kept
		{`{"Delay":"invalid"}`, initial},
		{`{"Delay":"-1s"}`, initial},
		{`{"Active":true}`, initial},
	}
	for _, test := range tests {
		conf := DelayBeforeCommandsConfiguration{Delay: Duration{Duration: initial}}
		if err := json.Unmarshal([]byte(test.json), &conf); err != nil {
			t.Errorf("%s: %v", test.json, err)
		} else if conf.Delay.Duration != test.want {
			t.Errorf("%s: got %s, want %s", test.json, conf.Delay, test.want)
		}
	}
}

func TestDurationToJSON(t *testing.T) {
	content, err := json.Marshal(DelayBeforeCommandsConfiguration{Active: true, Delay: Duration{Duration: 500 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"Active":true,"Delay":"500ms"}`; string(content) != want {
		t.Errorf("got %s, want %s", content, want)
	}
}

func TestLoadShippedConfigurations(t *testing.T) {
	for _, name := range []string{"sol-basic-configuration.json", "sol-full-configuration.json"} {
		conf := &Configuration{}
		conf.InitDefaultConfiguration()
		if err := conf.Load("../resources/configuration/default/" + name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if conf.AvoidDualUDPSending.Delay.Duration != 100*time.Millisecond {
			t.Errorf("%s: got delay %s, want 100ms", name, conf.AvoidDualUDPSending.Delay)
		}
		conf.ApplyDefaults()
		if problems, err := conf.Validate(); len(problems) != 0 || err != nil {
			t.Errorf("%s: got problems %q, error %v", name, problems, err)
		}
	}
}

func TestParseListener(t *testing.T) {
	tests := []struct {
		listener string
		nature   string // empty if ignored
		port     int
		valid    bool
	}{
		{"UDP", LISTENER_UDP, DEFAULT_PORT_UDP, true},
		{"UDP:", LISTENER_UDP, DEFAULT_PORT_UDP, true},
		{"udp:7", LISTENER_UDP, 7, true},
		{"HTTP", LISTENER_HTTP, DEFAULT_PORT_HTTP, true},
		{"HTTP:65535", LISTENER_HTTP, 65535, true},
		{"HTTPS", LISTENER_HTTPS, DEFAULT_PORT_HTTPS, true},
		{"https:443", LISTENER_HTTPS, 443, true},
		{"HTTPS:0", LISTENER_HTTPS, DEFAULT_PORT_HTTPS, false},
		{"HTTP:65536", LISTENER_HTTP, DEFAULT_PORT_HTTP, false},
		{"HTTP:0", LISTENER_HTTP, DEFAULT_PORT_HTTP, false},
		{"HTTP:-1", LISTENER_HTTP, DEFAULT_PORT_HTTP, false},
		{"HTTP:127.0.0.1:80", LISTENER_HTTP, DEFAULT_PORT_HTTP, false},
		{"UDP:abc", LISTENER_UDP, DEFAULT_PORT_UDP, false},
		{"TCP:9", "", 0, false},
		{"", "", 0, false},
	}
	for _, test := range tests {
		got, err := parseListener(test.listener)
		want := ListenerConfiguration{active: test.nature != "", nature: test.nature, port: test.port}
		if got != want || (err == nil) != test.valid {
			t.Errorf("[%s]: got %+v (error %v), want %+v", test.listener, got, err, want)
		}
	}
}

func TestApplyDefaults(t *testing.T) {
	conf := &Configuration{Listeners: []string{"UDP", "TCP:1", "HTTP:80"}}
	conf.ApplyDefaults()
	if len(conf.Commands) == 0 || len(conf.listenersConfiguration) != 2 {
		t.Errorf("got commands %+v, listeners %+v", conf.Commands, conf.listenersConfiguration)
	}

	conf = &Configuration{Commands: []CommandConfiguration{{Operation: "halt"}}}
	conf.ApplyDefaults()
	want := CommandConfiguration{Operation: "halt", IsDefault: true, CommandType: COMMAND_TYPE_EXTERNAL}
	if len(conf.Commands) != 1 || conf.Commands[0] != want {
		t.Errorf("got %+v, want %+v", conf.Commands, want)
	}
}

func TestValidateProblems(t *testing.T) {
	command := func(operation string, isDefault bool) CommandConfiguration {
		return CommandConfiguration{Operation: operation, Command: "true", IsDefault: isDefault}
	}
	tests := []struct {
		name      string
		listeners []string
		commands  []CommandConfiguration
		want      []string // expected content of each problem
	}{
		{"valid", []string{"UDP", "HTTP"}, []CommandConfiguration{command("a", true), command("b", false)}, nil},
		{"no default", []string{"UDP"}, []CommandConfiguration{command("a", false), command("b", false)}, []string{"none of the [2]"}},
		{"several defaults", []string{"UDP"}, []CommandConfiguration{command("a", true), command("b", true)}, []string{"[a, b]"}},
		{"all listeners", []string{"TCP", "UDP:abc", "HTTP:0"}, nil, []string{"[TCP]", "[UDP:abc]", "[HTTP:0]"}},
		{"no listener", nil, nil, []string{"no valid listener"}},
		{"duplicate with HTTP", []string{"HTTP"}, []CommandConfiguration{command("a", true), command("a", false)}, []string{"several times"}},
		{"duplicate with HTTPS", []string{"HTTPS"}, []CommandConfiguration{command("a", true), command("a", false)}, []string{"several times"}},
		{"no command line", []string{"UDP"}, []CommandConfiguration{command("a", true), {Operation: "halt"}}, []string{"[halt] has no [Command]"}},
		{"no command line needed", []string{"UDP"}, []CommandConfiguration{{Operation: "sleep", CommandType: COMMAND_TYPE_INTERNAL_DLL, IsDefault: true}}, nil},
		{"shell", []string{"UDP"}, []CommandConfiguration{{Operation: "a", Command: "true && true", CommandType: COMMAND_TYPE_SHELL, IsDefault: true}}, nil},
		{"duplicate without HTTP", []string{"UDP"}, []CommandConfiguration{command("a", true), command("a", false)}, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			conf := &Configuration{Listeners: test.listeners, Commands: test.commands}
			conf.ApplyDefaults()
			problems, err := conf.Validate()
			if err != nil {
				t.Errorf("got error %v", err)
			}
			if len(problems) != len(test.want) {
				t.Fatalf("got %q, want %q", problems, test.want)
			}
			for idx := range problems {
				if !strings.Contains(problems[idx], test.want[idx]) {
					t.Errorf("got %q, want it to contain %q", problems[idx], test.want[idx])
				}
			}
		})
	}
}

func TestHTTPOutputProblems(t *testing.T) {
	for output, valid := range map[string]bool{"": true, "XML": true, "json": true, "yaml": false} {
		conf := &Configuration{Listeners: []string{"HTTP"}, HTTPOutput: output}
		conf.ApplyDefaults()
		problems, err := conf.Validate()
		if reported := len(problems) == 1 && strings.Contains(problems[0], "["+output+"]"); err != nil || reported == valid || len(problems) > 1 {
			t.Errorf("[%s] : got %q, error [%v]", output, problems, err)
		}
	}
}

func TestLogLevelIgnoresCase(t *testing.T) {
	previous := logger.handler.level.Level()
	defer logger.SetLogLevel(previous)
	for level, expected := range map[string]slog.Level{"debug": slog.LevelDebug, "Info": slog.LevelInfo, "WARNING": slog.LevelWarn, "off": LevelOff} {
		conf := &Configuration{LogLevel: level}
		if err := conf.RefineLogger(); err != nil || logger.handler.level.Level() != expected {
			t.Errorf("[%s] : got level [%s], error [%v]", level, logger.handler.level.Level(), err)
		}
	}
}

func TestInvalidDelaysAreReported(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "sol.json")
	content := `{"AvoidDualUDPSending":{"Active":true,"Delay":""},"DelayBeforeCommands":{"Active":true,"Delay":"soon"}}`
	if err := os.WriteFile(fileName, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	conf := &Configuration{}
	conf.InitDefaultConfiguration()
	if err := conf.Load(fileName); err != nil {
		t.Fatal(err)
	}
	conf.ApplyDefaults()
	problems, err := conf.Validate()
	if err != nil {
		t.Errorf("got error %v", err)
	}
	want := []string{
		"invalid delay [] in [AvoidDualUDPSending], the default delay [100ms] is used instead",
		"invalid delay [soon] in [DelayBeforeCommands], the default delay [500ms] is used instead",
	}
	if !slices.Equal(problems, want) {
		t.Errorf("got %q, want %q", problems, want)
	}
}

func TestLoadConfigurationReturnsAllErrors(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "sol.json")
	content := `{"LogLevel":"LOUD","Commands":[{"Operation":"a","Type":"bad1","Default":true},{"Operation":"b","Type":"bad2"},{"Operation":"c","Type":"shell"},{"Operation":"d","Type":"shell","Command":" "}]}`
	if err := os.WriteFile(fileName, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := loadConfiguration(fileName)
	if err == nil {
		t.Fatal("no error returned")
	}
	for _, want := range []string{"[LOUD]", "[bad1]", "[bad2]", "[c] has the type [shell] but no [Command]", "[d] has the type [shell] but no [Command]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s not found in %q", want, err)
		}
	}
}

func TestKeyIsRedacted(t *testing.T) {
	conf := &Configuration{Auth: AuthConfiguration{Key: "s3cret"}}
	if dump := fmt.Sprintf("%+v", conf); strings.Contains(dump, "s3cret") || !strings.Contains(dump, "Key:******") {
		t.Errorf("got %s", dump)
	}
}

func TestGeneratedConfiguration(t *testing.T) {
	keys := make(map[string]bool)
	for range 2 {
		content, err := generateConfiguration()
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Join(t.TempDir(), "sol.json")
		if err := os.WriteFile(name, content, 0600); err != nil {
			t.Fatal(err)
		}
		conf := &Configuration{}
		conf.InitDefaultConfiguration()
		if err := conf.Load(name); err != nil {
			t.Fatal(err)
		}
		conf.ApplyDefaults()
		if problems, err := conf.Validate(); len(problems) != 0 || err != nil {
			t.Errorf("got problems %q, error %v", problems, err)
		}
		if len(conf.Auth.Key) != 16 || conf.Discovery.Active || conf.BroadcastIP != "" {
			t.Errorf("got %s", content)
		}
		if conf.Id != localIdentity("").Id {
			t.Errorf("got identifier %q", conf.Id)
		}
		keys[conf.Auth.Key] = true
	}
	if len(keys) != 2 {
		t.Error("same key generated twice")
	}
}

func TestGeneratedKeysMixCases(t *testing.T) {
	var keys strings.Builder
	for range 100 {
		keys.WriteString(generateKey())
	}
	for _, characters := range []string{"ABCDEFGH", "abcdefgh", "23456789"} {
		if !strings.ContainsAny(keys.String(), characters) {
			t.Errorf("none of %s in 100 keys", characters)
		}
	}
	if strings.ContainsAny(keys.String(), "0O1Il") {
		t.Error("ambiguous character found")
	}
}

func TestDiscoveryAndKeyConfiguration(t *testing.T) {
	tests := []struct {
		json     string
		active   bool
		problems int
	}{
		{`{}`, false, 0},
		{`{"Discovery":{"Active":true}}`, true, 0},
		{`{"Discovery":{"Active":true},"Listeners":["UDP"]}`, true, 1},
		{`{"Discovery":{"Active":true},"Listeners":["HTTPS"]}`, true, 1},
		{`{"Discovery":{"Active":true},"Listeners":["HTTP","HTTPS"]}`, true, 0},
		{`{"TLS":{"CertFile":"a"}}`, false, 1},
		{`{"TLS":{"CertFile":"a","KeyFile":"b"}}`, false, 0},
		{`{"Auth":{"Key":"a b"}}`, false, 1},
	}
	for _, test := range tests {
		conf := &Configuration{}
		conf.InitDefaultConfiguration()
		if !conf.Auth.isEmpty() {
			t.Error("authentication required by default")
		}
		if err := json.Unmarshal([]byte(test.json), conf); err != nil {
			t.Fatal(err)
		}
		conf.ApplyDefaults()
		problems, err := conf.Validate()
		if conf.Discovery.Active != test.active || len(problems) != test.problems || err != nil {
			t.Errorf("%s: got active %t, problems %q, error %v", test.json, conf.Discovery.Active, problems, err)
		}
	}
}
