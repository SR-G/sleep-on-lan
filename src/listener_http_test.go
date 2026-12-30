package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestFindOperationConflicts(t *testing.T) {
	tests := []struct {
		name       string
		operations []string
		want       []string // expected content of each conflict
	}{
		{"none", []string{"sleep", "halt", "a/b", "state"}, nil},
		{"duplicate", []string{"sleep", "halt", "sleep"}, []string{"command [cmd2]"}},
		{"built-in", []string{"quit", "sleep", "state/local", "state/local/online"}, []string{"command [cmd0]", "command [cmd2]", "command [cmd3]"}},
		{"built-in twice", []string{"quit", "quit"}, []string{"built-in", "built-in"}},
		{"wildcards", []string{":a", "a*"}, []string{"command [cmd0]", "command [cmd1]"}},
		{"slashes", []string{"/a", "a/", "a b"}, []string{"command [cmd0]", "command [cmd1]"}},
		{"empty", []string{"", "sleep"}, []string{"no operation name"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var commands []CommandConfiguration
			for idx, operation := range test.operations {
				commands = append(commands, CommandConfiguration{Operation: operation, Command: "cmd" + string(rune('0'+idx))})
			}
			got := findOperationConflicts(commands)
			if len(got) != len(test.want) {
				t.Fatalf("got %q, want %d conflicts", got, len(test.want))
			}
			for idx := range got {
				if !strings.Contains(got[idx], test.want[idx]) {
					t.Errorf("got %q, want it to contain %q", got[idx], test.want[idx])
				}
			}
		})
	}
}

func TestOutputFormat(t *testing.T) {
	tests := []struct {
		name     string
		output   string // HTTPOutput
		path     string
		accept   []string
		wantJSON bool
	}{
		{"nothing requested", "XML", "/noop", nil, false},
		{"JSON", "XML", "/noop", []string{"application/json"}, true},
		{"JSON on the index page", "XML", "/", []string{"application/json"}, true},
		{"JSON among others", "XML", "/noop", []string{"Application/JSON; charset=utf-8, text/plain, */*"}, true},
		{"several headers", "XML", "/noop", []string{"text/plain", "application/json"}, true},
		{"curl", "XML", "/noop", []string{"*/*"}, false},
		{"browser", "XML", "/noop", []string{"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"}, false},
		{"JSON preferred", "XML", "/noop", []string{"application/xml;q=0.5, application/json"}, true},
		{"XML preferred", "XML", "/noop", []string{"application/json;q=0.5, text/xml"}, false},
		{"no preference", "XML", "/noop", []string{"application/json, application/xml"}, false},
		{"JSON refused", "XML", "/noop", []string{"application/json;q=0"}, false},
		{"invalid", "XML", "/noop", []string{"application/json;q=x, ;;"}, false},
		{"format wins", "XML", "/noop?format=XML", []string{"application/json"}, false},
		{"format JSON", "XML", "/noop?format=json", []string{"text/xml"}, true},
		{"configuration wins", "JSON", "/noop", []string{"text/xml"}, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			conf := testConfiguration()
			conf.HTTPOutput = test.output
			response := request(t.Context(), NewDaemon(conf, instantRunner{}), test.path, func(r *http.Request) {
				for _, accept := range test.accept {
					r.Header.Add("Accept", accept)
				}
			})
			contentType, start := "text/xml", "<"
			if test.wantJSON {
				contentType, start = "application/json", "{"
			}
			if got := response.Header().Get("Content-Type"); !strings.HasPrefix(got, contentType) || !strings.HasPrefix(response.Body.String(), start) {
				t.Errorf("got content type %q, body %s, want %s", got, response.Body, contentType)
			}
		})
	}
}

// Clients read these lists without checking whether they are null
func TestEmptyListsInJSON(t *testing.T) {
	d := NewDaemon(Configuration{HTTPOutput: "JSON"}, newFakeRunner())
	body := request(t.Context(), d, "/", nil).Body.String()
	for _, want := range []string{`"Operations": []`, `"Commands": []`, `"Listeners": []`} {
		if !strings.Contains(body, want) {
			t.Errorf("%s not found in %s", want, body)
		}
	}
	if strings.Contains(body, "null") {
		t.Errorf("null found in %s", body)
	}
}
