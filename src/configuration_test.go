package main

import (
	"encoding/json"
	"fmt"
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
		{`{"Delay":""}`, 0},
		{`{"Delay":"invalid"}`, 0},
		{`{"Active":true}`, initial}, // default value is kept
	}
	for _, test := range tests {
		conf := DelayBeforeCommandsConfiguration{Delay: Duration{initial}}
		if err := json.Unmarshal([]byte(test.json), &conf); err != nil {
			t.Errorf("%s: %v", test.json, err)
		} else if conf.Delay.Duration != test.want {
			t.Errorf("%s: got %s, want %s", test.json, conf.Delay, test.want)
		}
	}
}

func TestDurationToJSON(t *testing.T) {
	content, err := json.Marshal(DelayBeforeCommandsConfiguration{Active: true, Delay: Duration{500 * time.Millisecond}})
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
	}
}
