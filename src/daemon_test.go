package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// fakeRunner reports the commands it receives, each one being "running" until release is closed or receives a value
type fakeRunner struct {
	started chan string
	release chan struct{}
	err     error // returned by Run
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{started: make(chan string, 10), release: make(chan struct{})}
}

func (r *fakeRunner) Run(command CommandConfiguration) error {
	r.started <- command.Command
	<-r.release
	return r.err
}

func (r *fakeRunner) waitStarted(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-r.started:
		if got != want {
			t.Fatalf("got command %q, want %q", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("command %q not executed", want)
	}
}

func testConfiguration() Configuration {
	return Configuration{Commands: []CommandConfiguration{
		{Operation: "sleep", Command: "first"},
		{Operation: "sleep", Command: "default", IsDefault: true},
		{Operation: "halt", Command: "halt"},
	}}
}

func TestTriggerLookup(t *testing.T) {
	runner := newFakeRunner()
	defer close(runner.release)
	d := NewDaemon(testConfiguration(), runner)

	if d.Trigger(t.Context(), testOrigin, "unknown") {
		t.Error("unknown operation accepted")
	}
	if !d.Trigger(t.Context(), testOrigin, "sleep") {
		t.Error("sleep rejected")
	}
	runner.waitStarted(t, "first")
	// Another command, even if it has the same name : not blocked by the first one
	if !d.TriggerDefault(t.Context(), testOrigin) {
		t.Error("default command rejected")
	}
	runner.waitStarted(t, "default")
}

func TestTriggerDelayAndDuplicates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		runner := newFakeRunner()
		conf := testConfiguration()
		conf.DelayBeforeCommands = DelayBeforeCommandsConfiguration{Active: true, Delay: Duration{Duration: time.Second}}
		d := NewDaemon(conf, runner)

		if !d.Trigger(t.Context(), testOrigin, "halt") {
			t.Fatal("first trigger rejected")
		}
		time.Sleep(999 * time.Millisecond)
		synctest.Wait()
		if len(runner.started) != 0 {
			t.Error("command executed before the end of the delay")
		}
		if d.Trigger(t.Context(), testOrigin, "halt") {
			t.Error("duplicate accepted during the delay")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if len(runner.started) != 1 {
			t.Error("command not executed after the delay")
		}
		if d.Trigger(t.Context(), testOrigin, "halt") {
			t.Error("duplicate accepted while running")
		}
		close(runner.release)
		synctest.Wait()
		if !d.Trigger(t.Context(), testOrigin, "halt") {
			t.Error("trigger rejected whereas the previous command has ended")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if len(runner.started) != 2 {
			t.Errorf("got %d executions, want 2", len(runner.started))
		}
	})
}

func TestCommandResultIsLogged(t *testing.T) {
	// Commands started by other tests may still be ending, hence the lock, and hence no check on what must not be logged
	var output bytes.Buffer
	setWriter := func(writer io.Writer) io.Writer {
		logger.handler.mutex.Lock()
		defer logger.handler.mutex.Unlock()
		previous := logger.handler.writer
		logger.handler.writer = writer
		return previous
	}

	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{"success", nil, "Command correctly executed"},
		{"failure", errors.New("refused by the system"), "refused by the system"},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				output.Reset()
				previous := setWriter(&output)
				defer setWriter(previous)
				runner := newFakeRunner()
				runner.err = test.err
				close(runner.release)
				d := NewDaemon(testConfiguration(), runner)

				d.Trigger(t.Context(), testOrigin, "halt")
				synctest.Wait()
				setWriter(previous)
				if !strings.Contains(output.String(), test.want) {
					t.Errorf("got %q, want %q in it", output.String(), test.want)
				}
				if !d.Trigger(t.Context(), testOrigin, "halt") {
					t.Error("trigger rejected whereas the previous command has ended")
				}
				synctest.Wait()
			})
		})
	}
}

func TestPendingCommandIsDroppedOnStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		runner := newFakeRunner()
		conf := testConfiguration()
		conf.AvoidDualUDPSending = AvoidDualUDPSendingConfiguration{Active: true, Delay: Duration{Duration: time.Second}}
		d := NewDaemon(conf, runner)
		ctx, cancel := context.WithCancel(t.Context())
		d.TriggerDefault(ctx, testOrigin)
		cancel()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if len(runner.started) != 0 {
			t.Error("command executed after the stop")
		}
	})
}

func TestUDPNotBlockedByRunningCommand(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	client, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	runner := newFakeRunner()
	d := NewDaemon(testConfiguration(), runner)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	received := make(chan string, 10)
	stopped := make(chan error, 1)
	go func() {
		stopped <- d.serveUDP(ctx, conn, func(mac net.HardwareAddr) bool {
			received <- mac.String()
			return true
		})
	}()

	packet, err := EncodeMagicPacket("06:05:04:03:02:01")
	if err != nil {
		t.Fatal(err)
	}
	// The first command never ends during the test, all packets have to be read nevertheless
	for range 3 {
		if _, err := client.Write(packet); err != nil {
			t.Fatal(err)
		}
		select {
		case mac := <-received:
			if mac != "01:02:03:04:05:06" {
				t.Errorf("got mac %s", mac)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("packet not read")
		}
	}
	runner.waitStarted(t, "default")

	cancel()
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("got %v on a regular stop", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("UDP listener not stopped")
	}
	// Once the loop has ended, every packet has been handled
	if len(runner.started) != 0 {
		t.Error("command executed several times")
	}
	close(runner.release)
}

func TestHTTPRoutes(t *testing.T) {
	runner := newFakeRunner()
	defer close(runner.release)
	conf := testConfiguration()
	conf.HTTPOutput = "JSON"
	quit := false
	handler := NewDaemon(conf, runner).newHTTPHandler(t.Context(), func() { quit = true })
	get := func(path string) string {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: got status %d", path, recorder.Code)
		}
		return recorder.Body.String()
	}

	if body := get("/halt"); !strings.Contains(body, `"Result": true`) {
		t.Errorf("first request: got %s", body)
	}
	runner.waitStarted(t, "halt")
	if body := get("/halt/"); !strings.Contains(body, `"Result": false`) {
		t.Errorf("request while running: got %s", body)
	}
	if quit {
		t.Error("quit called too early")
	}
	get("/quit")
	if !quit {
		t.Error("quit not called")
	}
}

func TestHTTPWakeOnLan(t *testing.T) {
	tests := []struct {
		name        string
		mac         string
		broadcastIP string
		want        string
	}{
		{"sent", "01:02:03:04:05:06", "127.0.0.1", `"Result": true`},
		{"invalid MAC", "invalid", "127.0.0.1", `"Result": false`},
		{"misplaced separators", "0102:0304:05:0607", "127.0.0.1", `"Result": false`},
		{"8 bytes MAC", "01:02:03:04:05:06:07:08", "127.0.0.1", `"Result": false`},
		{"not sent", "01:02:03:04:05:06", "::1", `"Result": false`}, // IPv6 is not supported
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			conf := Configuration{HTTPOutput: "JSON", BroadcastIP: test.broadcastIP}
			handler := NewDaemon(conf, newFakeRunner()).newHTTPHandler(t.Context(), func() {})
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/wol/"+test.mac, nil))
			if body := recorder.Body.String(); recorder.Code != http.StatusOK || !strings.Contains(body, test.want) {
				t.Errorf("got status %d, body %s, want %s", recorder.Code, body, test.want)
			}
		})
	}
}

func TestRunWithPortAlreadyUsed(t *testing.T) {
	used, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer used.Close()
	conf := testConfiguration()
	conf.listenersConfiguration = []ListenerConfiguration{
		{active: true, nature: LISTENER_HTTP}, // any free port
		{active: true, nature: LISTENER_UDP, port: used.LocalAddr().(*net.UDPAddr).Port},
	}

	conf.ExitIfAnyPortIsAlreadyUsed = true
	if err := NewDaemon(conf, newFakeRunner()).Run(t.Context()); err == nil {
		t.Error("no error returned")
	}

	conf.ExitIfAnyPortIsAlreadyUsed = false
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := NewDaemon(conf, newFakeRunner()).Run(ctx); err != nil {
		t.Errorf("got %v on a regular stop", err)
	}
	if ctx.Err() == nil {
		t.Error("daemon stopped by itself")
	}
}
