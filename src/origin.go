package main

import (
	"net/http"
	"strings"
)

// Sources of the triggers. Clients rely on these values, which are on the index page
const (
	SOURCE_UDP                = "udp"
	SOURCE_HTTP               = "http"          // generic, curl, browser, etc.
	SOURCE_HTTP_COMPANION     = "companion"     // also HTTP, but sent by sleep-on-lan-companion
	SOURCE_HTTP_HOMEASSISTANT = "homeassistant" // also HTTP, but sent by the Home Assistant integration
)

// Product names sent by the known clients, optionally followed by "/<version>"
const (
	USER_AGENT_SLEEP_ON_LAN_COMPANION = "sleep-on-lan-companion"
	USER_AGENT_HOMEASSISTANT          = "sleep-on-lan-homeassistant"
)

// Origin tells what has triggered a command. It is only an information : any HTTP client can pretend to be another one
type Origin struct {
	Source  string
	Address string // only for the logs, as everybody may be able to read the index page
}

func (o Origin) String() string { return o.Source + " from " + o.Address }

func httpOrigin(request *http.Request) Origin {
	origin := Origin{Source: SOURCE_HTTP, Address: request.RemoteAddr}
	product, _, _ := strings.Cut(request.UserAgent(), " ")
	switch name, _, _ := strings.Cut(product, "/"); name {
	case USER_AGENT_SLEEP_ON_LAN_COMPANION:
		origin.Source = SOURCE_HTTP_COMPANION
	case USER_AGENT_HOMEASSISTANT:
		origin.Source = SOURCE_HTTP_HOMEASSISTANT
	}
	return origin
}
