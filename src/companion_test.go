package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// request calls the HTTP handler of the daemon
func request(ctx context.Context, d *Daemon, path string, prepare func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if prepare != nil {
		prepare(r)
	}
	recorder := httptest.NewRecorder()
	d.newHTTPHandler(ctx, func() {}).ServeHTTP(recorder, r)
	return recorder
}

func TestAuthentication(t *testing.T) {
	bearer := func(value string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", value) }
	}
	basic := func(login, password string) func(*http.Request) {
		return func(r *http.Request) { r.SetBasicAuth(login, password) }
	}
	none := AuthConfiguration{}
	onlyBasic := AuthConfiguration{Login: "john", Password: "pwd"}
	onlyKey := AuthConfiguration{Key: "KEY"}
	both := AuthConfiguration{Login: "john", Password: "pwd", Key: "KEY"}
	tests := []struct {
		name    string
		auth    AuthConfiguration
		path    string
		prepare func(*http.Request)
		want    int
	}{
		{"none", none, "/", nil, 200},
		{"basic: missing", onlyBasic, "/", nil, 401},
		{"basic: valid", onlyBasic, "/", basic("john", "pwd"), 200},
		{"basic: wrong password", onlyBasic, "/", basic("john", "x"), 401},
		{"basic: empty key", onlyBasic, "/", bearer("Bearer "), 401},
		{"key: missing", onlyKey, "/", nil, 401},
		{"key: valid", onlyKey, "/", bearer("Bearer KEY"), 200},
		{"key: scheme is case insensitive", onlyKey, "/", bearer("bearer KEY"), 200},
		{"key: wrong", onlyKey, "/", bearer("Bearer key"), 401},
		{"key: empty", onlyKey, "/", bearer("Bearer "), 401},
		{"key: no scheme", onlyKey, "/", bearer("KEY"), 401},
		{"key: empty basic credentials", onlyKey, "/", basic("", ""), 401},
		{"key: in the URL", onlyKey, "/?key=KEY&Authorization=Bearer%20KEY&access_token=KEY", nil, 401},
		{"both: basic", both, "/", basic("john", "pwd"), 200},
		{"both: key", both, "/", bearer("Bearer KEY"), 200},
		{"both: wrong key", both, "/", bearer("Bearer x"), 401},
		{"noop: key", onlyKey, "/noop", bearer("Bearer KEY"), 200},
		{"noop: no key", onlyKey, "/noop", nil, 401},
		{"command: no key", onlyKey, "/halt", nil, 401},
		{"cancel: no key", onlyKey, "/cancel", nil, 401},
		{"quit: no key", onlyKey, "/quit", nil, 401},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			conf := testConfiguration()
			conf.Auth = test.auth
			runner := newFakeRunner()
			recorder := request(t.Context(), NewDaemon(conf, runner), test.path, test.prepare)
			if recorder.Code != test.want {
				t.Errorf("got status %d, want %d", recorder.Code, test.want)
			}
			if (recorder.Code == 401) != (recorder.Header().Get("WWW-Authenticate") != "") {
				t.Errorf("got WWW-Authenticate %q", recorder.Header().Values("WWW-Authenticate"))
			}
			if strings.Contains(recorder.Body.String(), "KEY") {
				t.Errorf("key found in %s", recorder.Body)
			}
			if len(runner.started) != 0 {
				t.Error("command executed")
			}
		})
	}
}

func TestIndexContent(t *testing.T) {
	d := NewDaemon(testConfiguration(), newFakeRunner())
	d.identity = Identity{Id: "0123456789ab", Hostname: "nas"}
	d.last = &LastOperation{Operation: "halt", Status: OPERATION_STATUS_FAILURE}

	body := request(t.Context(), d, "/?format=JSON", nil).Body
	var fromJSON RestResult
	if err := json.Unmarshal(body.Bytes(), &fromJSON); err != nil {
		t.Fatal(err)
	}
	if fromJSON.Id != "0123456789ab" || fromJSON.Hostname != "nas" || fromJSON.Os == "" || fromJSON.LastOperation == nil || fromJSON.LastOperation.Status != "failure" {
		t.Errorf("got %s", body)
	}

	body = request(t.Context(), d, "/", nil).Body
	for _, want := range []string{"<id>0123456789ab</id>", "<hostname>nas</hostname>", "<os>", `<last-operation operation="halt"`} {
		if !strings.Contains(body.String(), want) {
			t.Errorf("%s not found in %s", want, body)
		}
	}
	if err := xml.Unmarshal(body.Bytes(), &struct{}{}); err != nil {
		t.Error(err)
	}

	d.last = nil
	if body := request(t.Context(), d, "/?format=JSON", nil).Body.String(); strings.Contains(body, "LastOperation") {
		t.Errorf("LastOperation without any command in %s", body)
	}
}

func TestSensitiveAndComment(t *testing.T) {
	var conf Configuration
	if err := json.Unmarshal([]byte(`{"Commands":[{"Operation":"halt","Command":"x","Default":true,"Sensitive":true,"Comment":"Stops \"all\" <now>"},{"Operation":"sleep","Command":"y"}]}`), &conf); err != nil {
		t.Fatal(err)
	}
	runner := newFakeRunner()
	close(runner.release)
	d := NewDaemon(conf, runner)

	var fromJSON RestResult
	if err := json.Unmarshal(request(t.Context(), d, "/?format=JSON", nil).Body.Bytes(), &fromJSON); err != nil {
		t.Fatal(err)
	}
	if got := fromJSON.Commands.Commands; !got[0].Sensitive || got[0].Comment != `Stops "all" <now>` || got[1].Sensitive || got[1].Comment != "" {
		t.Errorf("got %+v", got)
	}
	body := request(t.Context(), d, "/", nil).Body.String()
	if !strings.Contains(body, `sensitive="true" comment="Stops &#34;all&#34; &lt;now&gt;"`) || strings.Count(body, "comment=") != 1 {
		t.Errorf("got %s", body)
	}

	// Only an information : the command is still executed
	request(t.Context(), d, "/halt", nil)
	runner.waitStarted(t, "x")
}

func TestNoopAndCancelDoNotReplaceConfiguredOperations(t *testing.T) {
	runner := newFakeRunner()
	close(runner.release)
	conf := testConfiguration()
	for _, operation := range []string{"noop", "cancel"} {
		conf.Commands = append(conf.Commands, CommandConfiguration{Operation: operation, Command: "user-" + operation})
	}
	if conflicts := findOperationConflicts(conf.Commands[2:]); len(conflicts) != 2 {
		t.Errorf("got conflicts %q", conflicts)
	}
	d := NewDaemon(conf, runner)
	for _, operation := range []string{"noop", "cancel"} {
		request(t.Context(), d, "/"+operation, nil)
		runner.waitStarted(t, "user-"+operation)
	}
}

func TestLastOperation(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{"success", nil, OPERATION_STATUS_SUCCESS},
		{"failure", errors.New("s3cret output"), OPERATION_STATUS_FAILURE},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				runner := newFakeRunner()
				runner.err = test.err
				d := NewDaemon(testConfiguration(), runner)
				if d.Last() != nil {
					t.Error("last operation without any command")
				}
				d.TriggerDefault(t.Context(), testOrigin) // UDP
				synctest.Wait()
				if last := d.Last(); last == nil || last.Status != OPERATION_STATUS_RUNNING || last.Operation != "sleep" {
					t.Errorf("got %+v while running", last)
				}
				close(runner.release)
				synctest.Wait()
				request(t.Context(), d, "/noop", nil)
				if last := d.Last(); last.Status != test.want || last.Operation != "sleep" {
					t.Errorf("got %+v, want %s", last, test.want)
				}
				if body := request(t.Context(), d, "/", nil).Body.String(); strings.Contains(body, "s3cret") {
					t.Errorf("error found in %s", body)
				}
			})
		})
	}
}

// delayTest runs a test with a virtual clock, commands ending immediately
func delayTest(t *testing.T, test func(t *testing.T, d *Daemon, started func() int)) {
	synctest.Test(t, func(t *testing.T) {
		runner := newFakeRunner()
		close(runner.release)
		conf := testConfiguration()
		conf.HTTPOutput = "JSON"
		conf.DelayBeforeCommands = DelayBeforeCommandsConfiguration{Active: true, Delay: Duration{Duration: time.Second}}
		test(t, NewDaemon(conf, runner), func() int { synctest.Wait(); return len(runner.started) })
	})
}

func TestRequestedDelay(t *testing.T) {
	delayTest(t, func(t *testing.T, d *Daemon, started func() int) {
		if body := request(t.Context(), d, "/halt?delay=30m", nil).Body.String(); !strings.Contains(body, `"Result": true`) {
			t.Fatalf("got %s", body)
		}
		due := d.now().Add(30 * time.Minute).Format(time.RFC3339)
		if body := request(t.Context(), d, "/", nil).Body.String(); !strings.Contains(body, `"Due": "`+due) {
			t.Errorf("pending operation not found in %s", body)
		}
		time.Sleep(30*time.Minute - time.Second)
		if started() != 0 {
			t.Error("executed too early")
		}
		time.Sleep(time.Second)
		if started() != 1 {
			t.Error("not executed")
		}
		if len(d.Pending()) != 0 {
			t.Error("still pending")
		}
	})
}

func TestRequestedDelayIsNeverShorterThanTheConfiguredOne(t *testing.T) {
	delayTest(t, func(t *testing.T, d *Daemon, started func() int) {
		request(t.Context(), d, "/halt?delay=0s", nil)
		time.Sleep(999 * time.Millisecond)
		if started() != 0 {
			t.Error("executed too early")
		}
		if d.Trigger(t.Context(), testOrigin, "halt") {
			t.Error("duplicate accepted")
		}
		time.Sleep(time.Millisecond)
		if started() != 1 {
			t.Error("not executed")
		}
	})
}

func TestInvalidDelayExecutesNothing(t *testing.T) {
	delayTest(t, func(t *testing.T, d *Daemon, started func() int) {
		for _, delay := range []string{"", "30", "-1m", "25h", "abc"} {
			recorder := request(t.Context(), d, "/halt?delay="+delay, nil)
			if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), `"Result": false`) {
				t.Errorf("%q: got status %d, body %s", delay, recorder.Code, recorder.Body)
			}
		}
		time.Sleep(48 * time.Hour)
		if started() != 0 {
			t.Error("command executed")
		}
	})
}

func TestCancel(t *testing.T) {
	delayTest(t, func(t *testing.T, d *Daemon, started func() int) {
		cancel := func(want string) {
			t.Helper()
			if body := request(t.Context(), d, "/cancel", nil).Body.Bytes(); !bytes.Contains(body, []byte(`"Result": `+want)) {
				t.Errorf("got %s, want %s", body, want)
			}
		}
		cancel("false")
		request(t.Context(), d, "/halt?delay=10m", nil)
		request(t.Context(), d, "/sleep", nil) // not requested delay, also cancelled
		cancel("true")
		cancel("false")
		time.Sleep(time.Hour)
		if started() != 0 {
			t.Error("cancelled command executed")
		}
		request(t.Context(), d, "/halt", nil)
		time.Sleep(time.Second)
		if started() != 1 {
			t.Error("command not executed after a cancel")
		}
	})
}

func TestRequestedDelayIsReplaced(t *testing.T) {
	for _, test := range []struct {
		name    string
		first   string
		trigger func(ctx context.Context, d *Daemon) bool
	}{
		{"HTTP", "halt", func(ctx context.Context, d *Daemon) bool { return d.Trigger(ctx, testOrigin, "halt") }},
		{"UDP", "default", func(ctx context.Context, d *Daemon) bool { return d.TriggerDefault(ctx, testOrigin) }},
		{"other delay", "halt", func(ctx context.Context, d *Daemon) bool {
			return d.TriggerAfter(ctx, testOrigin, "halt", 5*time.Second)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			delayTest(t, func(t *testing.T, d *Daemon, started func() int) {
				d.conf.Commands[1].Operation = "default"
				if !d.TriggerAfter(t.Context(), testOrigin, test.first, 2*time.Hour) || !test.trigger(t.Context(), d) {
					t.Fatal("trigger rejected")
				}
				time.Sleep(5 * time.Second)
				if got := started(); got != 1 {
					t.Errorf("got %d executions, want 1", got)
				}
				time.Sleep(3 * time.Hour)
				if got := started(); got != 1 {
					t.Errorf("got %d executions once the first delay has ended, want 1", got)
				}
			})
		})
	}
}

func TestRequestedDelayIsDroppedAfterResume(t *testing.T) {
	delayTest(t, func(t *testing.T, d *Daemon, started func() int) {
		var suspended atomic.Int64
		d.now = func() time.Time { return wallClock().Add(time.Duration(suspended.Load())) }
		d.TriggerAfter(t.Context(), testOrigin, "halt", time.Hour)
		time.Sleep(time.Minute)
		synctest.Wait()
		suspended.Store(int64(8 * time.Hour))
		time.Sleep(2 * time.Hour)
		if started() != 0 {
			t.Error("command executed after the resume")
		}
		if len(d.Pending()) != 0 {
			t.Error("still pending")
		}
	})
}
