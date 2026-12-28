package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"

	// "os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	probing "github.com/prometheus-community/pro-bing"
	// "github.com/mdlayher/arp" // for mac > ip conversion
)

type RestResultHost struct {
	XMLName            xml.Name `xml:"host" json:"-"`
	Ip                 string   `xml:"ip,attr"`
	MacAddress         string   `xml:"mac,attr"`
	ReversedMacAddress string   `xml:"reversed-mac,attr" json:"-"`
}

type RestResultHosts struct {
	XMLName xml.Name `xml:"hosts" json:"-"`
	Hosts   []RestResultHost
}

type RestResultCommands struct {
	XMLName  xml.Name `xml:"commands" json:"-"`
	Commands []RestResultCommandConfiguration
}

type RestResultCommandConfiguration struct {
	XMLName   xml.Name `xml:"command" json:"-"`
	Operation string   `xml:"operation,attr"`
	Command   string   `xml:"command,attr"`
	IsDefault bool     `xml:"default,attr"`
	Type      string   `xml:"type,attr"`
}

type RestResultListeners struct {
	XMLName   xml.Name `xml:"listeners" json:"-"`
	Listeners []RestResultListenerConfiguration
}

type RestResultListenerConfiguration struct {
	XMLName xml.Name `xml:"listener" json:"-"`
	Type    string   `xml:"type,attr"`
	Port    int      `xml:"port,attr"`
	Active  bool     `xml:"active,attr"`
}

type RestResult struct {
	XMLName              xml.Name `xml:"result" json:"-"`
	Application          string   `xml:"application"`
	Version              string   `xml:"version,omitempty"`
	CompilationTimestamp string   `xml:"compilation-timestamp,omitempty"`
	Commit               string   `xml:"commit,omitempty"`
	Hosts                RestResultHosts
	Listeners            RestResultListeners
	Commands             RestResultCommands
}

type RestOperationResult struct {
	XMLName   xml.Name `xml:"result" json:"-"`
	Operation string   `xml:"operation"`
	Result    bool     `xml:"successful"`
}

// Time left to the ongoing requests when the daemon stops
const HTTP_SHUTDOWN_TIMEOUT = 2 * time.Second

const (
	HOST_STATE_ONLINE  = "online"
	HOST_STATE_OFFLINE = "offline"
	HOST_STATE_UNKNOWN = "unknown"
)

// Built-in routes, registered after the ones of the configured commands (and thus replacing them if they have the same name)
const (
	ROUTE_QUIT               = "quit"
	ROUTE_STATE_LOCAL        = "state/local"
	ROUTE_STATE_LOCAL_ONLINE = "state/local/online"
	ROUTE_STATE_IP           = "state/ip/:ip"
	ROUTE_WOL                = "wol/:mac"
)

type RestStateResult struct {
	XMLName xml.Name `xml:"result" json:"-"`
	State   string   `xml:"state"`
	Host    string   `xml:"host"`
}

func dumpRoute(route string) {
	logger.Infof("Registering route [" + colorer.Green("/"+route) + "]")
}

// findOperationConflicts describes the operations that can't be reached through HTTP, that hide a built-in route, or that match unexpected URLs
func findOperationConflicts(commands []CommandConfiguration) []string {
	var conflicts []string
	seen := make(map[string]bool)
	for _, command := range commands {
		operation := command.Operation
		switch operation {
		case ROUTE_QUIT, ROUTE_STATE_LOCAL, ROUTE_STATE_LOCAL_ONLINE, ROUTE_STATE_IP, ROUTE_WOL:
			conflicts = append(conflicts, fmt.Sprintf("Operation [%s] has the same name as a built-in route, command [%s] won't be available through HTTP", operation, command.Command))
			continue
		}
		if seen[operation] {
			conflicts = append(conflicts, fmt.Sprintf("Operation [%s] is defined several times, command [%s] won't be available through HTTP (only the first one is)", operation, command.Command))
		} else if operation == "" {
			conflicts = append(conflicts, fmt.Sprintf("Command [%s] has no operation name, it will be executed by [/] instead of displaying the status page", command.Command))
		} else if strings.ContainsAny(operation, ":*") {
			conflicts = append(conflicts, fmt.Sprintf("Operation [%s] contains [:] or [*], which are wildcards : command [%s] may be executed by other URLs", operation, command.Command))
		} else if strings.HasPrefix(operation, "/") || strings.HasSuffix(operation, "/") {
			conflicts = append(conflicts, fmt.Sprintf("Operation [%s] starts or ends with [/], command [%s] won't be available through HTTP under the expected URL", operation, command.Command))
		}
		seen[operation] = true
	}
	return conflicts
}

// func retrieveIpFromMac(mac strinc) string {
// requires defined interface ...
// }

func (d *Daemon) renderResult(c *echo.Context, status int, result interface{}) error {
	// c.Response().Header().Set(echo.HeaderContentType, echo.MIMEApplicationXMLCharsetUTF8) // echo.MIMETextXMLCharsetUTF8)

	// Proper formatting per what is expected in the query
	format := c.QueryParam("format")
	if strings.EqualFold(d.conf.HTTPOutput, "JSON") || strings.EqualFold(format, "JSON") {
		c.Response().Header().Set(echo.HeaderContentType, echo.MIMEApplicationJSONCharsetUTF8)
		return c.JSONPretty(status, result, "  ")
	} else {
		c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextXMLCharsetUTF8)
		return c.XMLPretty(status, result, "  ")
	}
	// c.Response().Write(b)
	// c.Response().Flush()
}

func pingIp(ip string) *RestStateResult {
	logger.Infof("Checking state of remote host with IP [" + ip + "]")
	result := &RestStateResult{
		Host:  ip,
		State: HOST_STATE_ONLINE,
	}
	pinger, err := probing.NewPinger(ip)
	if err != nil {
		logger.Errorf("Can't resolve host [%s] : %v", colorer.Red(ip), err)
		result.State = HOST_STATE_UNKNOWN
		return result
	}
	pinger.Count = 3
	// pinger.Interval = // default is 1s, which is fine
	pinger.Timeout = time.Second * 5
	pinger.SetPrivileged(true)
	runErr := pinger.Run()                                                                                                                                                                                                                                    // blocks until finished
	stats := pinger.Statistics()                                                                                                                                                                                                                              // get send/receive/rtt stats
	logger.Infof("Ping results for [" + stats.Addr + "], [" + strconv.Itoa(stats.PacketsSent) + "] packets transmitted, [" + strconv.Itoa(stats.PacketsRecv) + "] packets received, [" + strconv.FormatFloat(stats.PacketLoss, 'f', 2, 64) + "] packet loss") // , round-trip min/avg/max/stddev = " + stats.MinRtt + "/" + stats.AvgRtt + "/" + stats.MaxRtt + "/" + stats.StdDevRtt + "")
	if stats.PacketsRecv == 0 {
		if runErr != nil {
			// Nothing could be sent, so nothing is known about the remote host
			logger.Errorf("Can't ping host [%s] (rights problems when executing sol, maybe ?) : %v", colorer.Red(ip), runErr)
			result.State = HOST_STATE_UNKNOWN
		} else {
			result.State = HOST_STATE_OFFLINE
		}
	}
	return result
}

// newHTTPHandler registers all routes. ctx is the one of the daemon (and not of a request), quit stops the daemon
func (d *Daemon) newHTTPHandler(ctx context.Context, quit func()) *echo.Echo {
	// externalIp, _ := ExternalIP()
	// baseExternalUrl := "http://" + externalIp + ":" + strconv.Itoa(port)
	// logger.Infof("Now listening HTTP on port [" + strconv.Itoa(port) + "], urls will be : ")
	/*
		for key, value := range routes {
						logger.Infof(" - " + baseExternalUrl + key)
								}
	*/

	e := echo.New()

	// Has to be done before routing (= Pre, not Use), in order to have /sleep/ handled like /sleep
	e.Pre(middleware.RemoveTrailingSlash())

	// e.File("/", "public/index.html")
	// e.Static("/", "public")
	// e.Use(middleware.Gzip())

	if !d.conf.Auth.isEmpty() {
		e.Use(middleware.BasicAuth(func(c *echo.Context, username, password string) (bool, error) {
			if username == d.conf.Auth.Login && password == d.conf.Auth.Password {
				return true, nil
			}
			return false, nil
		}))
	}

	dumpRoute("")
	e.GET("/", func(c *echo.Context) error {
		result := &RestResult{}
		result.Application = Version.ApplicationName
		result.Version = Version.GetVersion()
		result.Commit = Version.Commit
		if Version.CompilationTimestamp != "" {
			result.CompilationTimestamp = Version.CompilationTimestamp
		}
		result.Hosts = RestResultHosts{}
		result.Listeners = RestResultListeners{}
		result.Commands = RestResultCommands{}

		interfaces := LocalNetworkMap()
		ips := make([]string, 0, len(interfaces))
		for key := range interfaces {
			ips = append(ips, key)
		}
		sort.Strings(ips)
		for _, ip := range ips {
			result.Hosts.Hosts = append(result.Hosts.Hosts, RestResultHost{Ip: ip, MacAddress: interfaces[ip], ReversedMacAddress: ReverseMacAddress(interfaces[ip])})
		}
		for _, listenerConfiguration := range d.conf.listenersConfiguration {
			result.Listeners.Listeners = append(result.Listeners.Listeners, RestResultListenerConfiguration{Type: listenerConfiguration.nature, Port: listenerConfiguration.port, Active: listenerConfiguration.active})
		}

		for _, commandConfiguration := range d.conf.Commands {
			result.Commands.Commands = append(result.Commands.Commands, RestResultCommandConfiguration{Type: commandConfiguration.CommandType, Operation: commandConfiguration.Operation, Command: commandConfiguration.Command, IsDefault: commandConfiguration.IsDefault})
		}

		return d.renderResult(c, http.StatusOK, result)
	})

	// N.B.: sleep operation is now registred through commands below
	for _, command := range d.conf.Commands {
		dumpRoute(command.Operation)
		e.GET("/"+command.Operation, func(c *echo.Context) error {
			// Not from the URL : an operation may itself contain a "/"
			operation := command.Operation
			result := &RestOperationResult{
				Operation: operation,
				Result:    d.Trigger(ctx, operation),
			}
			return d.renderResult(c, http.StatusOK, result)
		})
	}

	dumpRoute(ROUTE_QUIT)
	e.GET("/"+ROUTE_QUIT, func(c *echo.Context) error {
		result := &RestOperationResult{
			Operation: "quit",
			Result:    true,
		}
		logger.Infof("Quit command triggered")
		// The response is still sent, as the HTTP server waits for the ongoing requests
		defer quit()
		return d.renderResult(c, http.StatusOK, result)
	})

	dumpRoute(ROUTE_STATE_LOCAL_ONLINE)
	e.GET("/"+ROUTE_STATE_LOCAL_ONLINE, func(c *echo.Context) error {
		return c.String(http.StatusOK, "true")
	})

	dumpRoute(ROUTE_STATE_LOCAL)
	e.GET("/"+ROUTE_STATE_LOCAL, func(c *echo.Context) error {
		result := &RestStateResult{
			Host:  "localhost",
			State: HOST_STATE_ONLINE,
		}
		return d.renderResult(c, http.StatusOK, result)
	})

	dumpRoute(ROUTE_STATE_IP)
	e.GET("/"+ROUTE_STATE_IP, func(c *echo.Context) error {
		ip := c.Param("ip")
		result := pingIp(ip)
		return d.renderResult(c, http.StatusOK, result)
	})

	/*
		dumpRoute("state/mac/:mac")
		e.GET("/state/ip/:ip", func(c *echo.Context) error {
		mac := c.Param("mac")
		ip := retrieveIpFromMac(mac)
		result := pingIp(ip)
		return c.XMLPretty(http.StatusOK, result, "  ")
	*/

	dumpRoute(ROUTE_WOL)
	e.GET("/"+ROUTE_WOL, func(c *echo.Context) error {
		mac := c.Param("mac")
		logger.Infof("Now sending wol magic packet to MAC address [" + mac + "]")
		magicPacket, err := EncodeMagicPacket(mac)
		if err == nil {
			err = magicPacket.Wake(d.conf.BroadcastIP)
		}
		if err != nil {
			logger.Errorf("Error while sending magic packet to MAC address [%s] : %v", colorer.Red(mac), err)
		}
		result := &RestOperationResult{
			Operation: "wol",
			Result:    err == nil,
		}
		return d.renderResult(c, http.StatusOK, result)
	})

	return e
}

func (d *Daemon) listenHTTP(ctx context.Context, quit func(), port int) error {
	if d.conf.Auth.isEmpty() {
		logger.Infof("HTTP starting on port [" + colorer.Green(strconv.Itoa(port)) + "], without auth")
	} else {
		logger.Infof("HTTP starting on port [" + colorer.Green(strconv.Itoa(port)) + "], with auth activated : login [" + d.conf.Auth.Login + "], password [" + strings.Repeat("*", len(d.conf.Auth.Password)) + "]")
	}

	// Not e.Start() : it handles SIGINT / SIGTERM by itself, whereas this is up to main()
	server := echo.StartConfig{
		Address:         ":" + strconv.Itoa(port),
		HideBanner:      true,
		HidePort:        true,
		GracefulTimeout: HTTP_SHUTDOWN_TIMEOUT,
		OnShutdownError: func(err error) { logger.Warningf("Some HTTP requests were interrupted : %v", err) },
	}
	return server.Start(ctx, d.newHTTPHandler(ctx, quit))
}
