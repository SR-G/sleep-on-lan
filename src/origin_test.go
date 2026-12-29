package main

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

var testOrigin = Origin{Source: SOURCE_HTTP, Address: "10.0.0.2:1234"}

func TestHTTPOrigin(t *testing.T) {
	for userAgent, want := range map[string]string{
		"":                                    SOURCE_HTTP,
		"curl/8.0":                            SOURCE_HTTP,
		"sleep-on-lan-companion":              SOURCE_HTTP_COMPANION,
		"sleep-on-lan-companion/1.0 (x)":      SOURCE_HTTP_COMPANION,
		"sleep-on-lan-companion-fake":         SOURCE_HTTP,
		"curl/8.0 sleep-on-lan-companion":     SOURCE_HTTP,
		"sleep-on-lan-homeassistant":          SOURCE_HTTP_HOMEASSISTANT,
		"sleep-on-lan-homeassistant/1.0 (x)":  SOURCE_HTTP_HOMEASSISTANT,
		"sleep-on-lan-homeassistant-fake":     SOURCE_HTTP,
		"curl/8.0 sleep-on-lan-homeassistant": SOURCE_HTTP,
	} {
		request, _ := http.NewRequest(http.MethodGet, "/", nil)
		request.RemoteAddr = "10.0.0.2:1234"
		request.Header.Set("User-Agent", userAgent)
		if got := httpOrigin(request); got != (Origin{Source: want, Address: "10.0.0.2:1234"}) {
			t.Errorf("%q: got %+v, want %s", userAgent, got, want)
		}
	}
}

// The origin remains the one of the trigger, and not of the requests that read it
func TestOriginOnTheIndexPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := NewDaemon(testConfiguration(), instantRunner{})
		companion := func(r *http.Request) { r.Header.Set("User-Agent", USER_AGENT_SLEEP_ON_LAN_COMPANION) }
		index := func() (result RestResult) {
			body := request(t.Context(), d, "/?format=JSON", nil).Body.String()
			if err := json.Unmarshal([]byte(body), &result); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(body, "192.0.2.1") {
				t.Errorf("address of the client in %s", body)
			}
			return result
		}

		request(t.Context(), d, "/halt?delay=1h", companion)
		if pending := index().Pending.Operations; len(pending) != 1 || pending[0].Origin != SOURCE_HTTP_COMPANION {
			t.Errorf("got %+v", pending)
		}
		// Replaced by another trigger
		request(t.Context(), d, "/halt?delay=2h", nil)
		if pending := index().Pending.Operations; len(pending) != 1 || pending[0].Origin != SOURCE_HTTP {
			t.Errorf("got %+v", pending)
		}
		d.CancelPending()

		request(t.Context(), d, "/halt", companion)
		time.Sleep(time.Minute)
		synctest.Wait()
		if last := index().LastOperation; last == nil || last.Origin != SOURCE_HTTP_COMPANION {
			t.Errorf("got %+v", last)
		}
		if body := request(t.Context(), d, "/", nil).Body.String(); !strings.Contains(body, `origin="companion"`) {
			t.Errorf("got %s", body)
		}
	})
}

type instantRunner struct{}

func (instantRunner) Run(CommandConfiguration) error { return nil }

func TestUDPOrigin(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	d := NewDaemon(testConfiguration(), instantRunner{})
	go d.serveUDP(t.Context(), conn, func(net.HardwareAddr) bool { return true })
	sender, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	if _, err := sender.Write(make([]byte, 102)); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if last := d.Last(); last != nil {
			if last.Origin != (Origin{Source: SOURCE_UDP, Address: sender.LocalAddr().String()}) {
				t.Errorf("got %+v", last.Origin)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("no command started")
}
