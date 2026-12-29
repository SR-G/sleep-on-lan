package main

import (
	"net/http"
	"strings"
)

// Sources of the triggers. Clients rely on these values, which are on the index page
const (
	SOURCE_UDP       = "udp"
	SOURCE_HTTP      = "http"
	SOURCE_COMPANION = "companion" // also HTTP, but sent by sleep-on-lan-companion
)

// COMPANION_USER_AGENT is the product name sent by sleep-on-lan-companion, optionally followed by "/<version>"
const COMPANION_USER_AGENT = "sleep-on-lan-companion"

// Origin tells what has triggered a command. It is only an information : any HTTP client can pretend to be the companion
type Origin struct {
	Source  string
	Address string // only for the logs, as everybody may be able to read the index page
}

func (o Origin) String() string { return o.Source + " from " + o.Address }

func httpOrigin(request *http.Request) Origin {
	origin := Origin{Source: SOURCE_HTTP, Address: request.RemoteAddr}
	product, _, _ := strings.Cut(request.UserAgent(), " ")
	if name, _, _ := strings.Cut(product, "/"); name == COMPANION_USER_AGENT {
		origin.Source = SOURCE_COMPANION
	}
	return origin
}
