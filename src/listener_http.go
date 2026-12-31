package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/xml"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"runtime"
	"slices"

	// "os"
	"strconv"
	"strings"
	"sync"
	"time"

	sulslices "github.com/SR-G/sul/collections"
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
	Interface          string   `xml:"interface,attr"`
	Version            string   `xml:"version,attr"`
	Scope              string   `xml:"scope,attr"`
	Kind               string   `xml:"kind,attr"`
	Running            bool     `xml:"running,attr"`
	Main               bool     `xml:"main,attr"`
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
	Sensitive bool     `xml:"sensitive,attr"`
	Comment   string   `xml:"comment,attr,omitempty" json:",omitempty"`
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
	Id                   string   `xml:"id"`
	Hostname             string   `xml:"hostname"`
	Os                   string   `xml:"os"`
	OsName               string   `xml:"os-name,omitempty" json:",omitempty"`
	Hosts                RestResultHosts
	Listeners            RestResultListeners
	Commands             RestResultCommands
	Pending              RestResultPending
	LastOperation        *RestResultLastOperation `json:",omitempty"` // nil until a command has been started
}

// RestResultPending contains the commands waiting for a requested delay
type RestResultPending struct {
	XMLName    xml.Name `xml:"pending" json:"-"`
	Operations []RestResultPendingOperation
}

type RestResultPendingOperation struct {
	XMLName   xml.Name `xml:"operation" json:"-"`
	Operation string   `xml:"operation,attr"`
	Due       string   `xml:"due,attr"`
	Origin    string   `xml:"origin,attr"`
}

type RestResultLastOperation struct {
	XMLName   xml.Name `xml:"last-operation" json:"-"`
	Operation string   `xml:"operation,attr"`
	Time      string   `xml:"time,attr"`
	Status    string   `xml:"status,attr"`
	Origin    string   `xml:"origin,attr"`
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

// Built-in routes that, unlike the previous ones, never replace a configured command having the same name :
// existing configurations may already use these names
const (
	ROUTE_CANCEL      = "cancel"
	ROUTE_NOOP        = "noop"
	ROUTE_CERTIFICATE = "certificate" // the only one without authentication
)

type RestStateResult struct {
	XMLName xml.Name `xml:"result" json:"-"`
	State   string   `xml:"state"`
	Host    string   `xml:"host"`
}

func dumpRoutes(routes []string) {
	slices.Sort(routes)
	for _, route := range routes {
		logger.Infof("Registering route [" + colorer.Green(route) + "]")
	}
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
		case ROUTE_CANCEL, ROUTE_NOOP, ROUTE_CERTIFICATE:
			conflicts = append(conflicts, fmt.Sprintf("Operation [%s] has the same name as a built-in route, which is thus not available (command [%s] is)", operation, command.Command))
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

// prefersJSON tells whether the "Accept" headers ask for JSON rather than XML. Wildcards ask for nothing in particular
func prefersJSON(request *http.Request) bool {
	var jsonQuality, xmlQuality float64
	for _, accepted := range strings.Split(strings.Join(request.Header.Values(echo.HeaderAccept), ","), ",") {
		mediaType, params, err := mime.ParseMediaType(accepted)
		if err != nil {
			continue
		}
		quality := 1.0
		if value, ok := params["q"]; ok {
			if quality, err = strconv.ParseFloat(value, 64); err != nil {
				continue
			}
		}
		switch mediaType {
		case echo.MIMEApplicationJSON:
			jsonQuality = max(jsonQuality, quality)
		case echo.MIMEApplicationXML, echo.MIMETextXML:
			xmlQuality = max(xmlQuality, quality)
		}
	}
	return jsonQuality > xmlQuality
}

// wantsJSON : the configuration, then the "format" parameter, then the "Accept" header
func (d *Daemon) wantsJSON(c *echo.Context) bool {
	if strings.EqualFold(d.conf.HTTPOutput, "JSON") {
		return true
	}
	if format := c.QueryParam("format"); format != "" {
		return strings.EqualFold(format, "JSON")
	}
	return prefersJSON(c.Request())
}

func (d *Daemon) renderResult(c *echo.Context, status int, result interface{}) error {
	// c.Response().Header().Set(echo.HeaderContentType, echo.MIMEApplicationXMLCharsetUTF8) // echo.MIMETextXMLCharsetUTF8)

	// Proper formatting per what is expected in the query
	c.Response().Header().Add(echo.HeaderVary, echo.HeaderAccept)
	if d.wantsJSON(c) {
		c.Response().Header().Set(echo.HeaderContentType, echo.MIMEApplicationJSONCharsetUTF8)
		return c.JSONPretty(status, result, "  ")
	} else {
		c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextXMLCharsetUTF8)
		return c.XMLPretty(status, result, "  ")
	}
	// c.Response().Write(b)
	// c.Response().Flush()
}

// pingIp stops as soon as ctx is cancelled. The state is then unknown, unless the host has already answered
func pingIp(ctx context.Context, ip string) *RestStateResult {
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
	pinger.OnRecv = func(*probing.Packet) { pinger.Stop() } // one answer is enough, the other pings are only sent if there is none
	// pinger.Interval = // default is 1s, which is fine
	pinger.Timeout = time.Second * 5
	pinger.SetPrivileged(true)
	runErr := pinger.RunWithContext(ctx)                                                                                                                                                                                                                      // blocks until finished
	stats := pinger.Statistics()                                                                                                                                                                                                                              // get send/receive/rtt stats
	logger.Infof("Ping results for [" + stats.Addr + "], [" + strconv.Itoa(stats.PacketsSent) + "] packets transmitted, [" + strconv.Itoa(stats.PacketsRecv) + "] packets received, [" + strconv.FormatFloat(stats.PacketLoss, 'f', 2, 64) + "] packet loss") // , round-trip min/avg/max/stddev = " + stats.MinRtt + "/" + stats.AvgRtt + "/" + stats.MaxRtt + "/" + stats.StdDevRtt + "")
	if stats.PacketsRecv == 0 {
		if ctx.Err() != nil {
			logger.Infof("Ping of host [%s] interrupted, as the client has left or the daemon is stopping", colorer.Yellow(ip))
			result.State = HOST_STATE_UNKNOWN
		} else if runErr != nil {
			// Nothing could be sent, so nothing is known about the remote host
			logger.Errorf("Can't ping host [%s] (rights problems when executing sol, maybe ?) : %v", colorer.Red(ip), runErr)
			result.State = HOST_STATE_UNKNOWN
		} else {
			result.State = HOST_STATE_OFFLINE
		}
	}
	return result
}

// accepts checks the "Authorization" header, the only place where credentials are read : in a URL, a key would end up in logs and histories
func (a AuthConfiguration) accepts(request *http.Request) bool {
	equal := func(received, expected string) bool {
		return subtle.ConstantTimeCompare([]byte(received), []byte(expected)) == 1
	}
	if a.hasKey() {
		scheme, key, _ := strings.Cut(request.Header.Get(echo.HeaderAuthorization), " ")
		if strings.EqualFold(scheme, "Bearer") && equal(strings.TrimSpace(key), a.Key) {
			return true
		}
	}
	// Without this check, empty credentials would be accepted when only a key is defined
	if a.hasBasic() {
		login, password, ok := request.BasicAuth()
		return ok && equal(login, a.Login) && equal(password, a.Password)
	}
	return false
}

// authenticate is the middleware refusing the requests without valid credentials
func (a AuthConfiguration) authenticate(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if a.accepts(c.Request()) {
			return next(c)
		}
		// Basic is needed for browsers to display their login box
		if a.hasBasic() {
			c.Response().Header().Add(echo.HeaderWWWAuthenticate, `Basic realm="Restricted"`)
		}
		if a.hasKey() {
			c.Response().Header().Add(echo.HeaderWWWAuthenticate, `Bearer realm="Restricted"`)
		}
		return echo.ErrUnauthorized
	}
}

// requestedDelay reads the optional "delay" parameter, 0 if there is none
func requestedDelay(c *echo.Context) (time.Duration, error) {
	if !c.QueryParams().Has("delay") {
		return 0, nil
	}
	value := c.QueryParam("delay")
	delay, err := time.ParseDuration(value)
	if err != nil || delay < 0 || delay > MAX_REQUESTED_DELAY {
		return 0, fmt.Errorf("invalid delay [%s], expected is a duration like 90s or 1h30m, up to %s", value, MAX_REQUESTED_DELAY)
	}
	return delay, nil
}

// handleIndex describes the host, its configuration and the state of the commands
func (d *Daemon) handleIndex(c *echo.Context) error {
	result := &RestResult{}
	result.Application = Version.ApplicationName
	result.Version = Version.GetVersion()
	result.Commit = Version.Commit
	if Version.CompilationTimestamp != "" {
		result.CompilationTimestamp = Version.CompilationTimestamp
	}
	result.Id = d.identity.Id
	result.Hostname = d.identity.Hostname
	result.Os = runtime.GOOS
	result.OsName = d.identity.OsName
	// Never nil : an empty list would otherwise be null in JSON, instead of []
	result.Hosts.Hosts = []RestResultHost{}
	result.Listeners.Listeners = []RestResultListenerConfiguration{}
	result.Commands.Commands = []RestResultCommandConfiguration{}
	result.Pending.Operations = []RestResultPendingOperation{}

	for _, address := range LocalAddresses() {
		result.Hosts.Hosts = append(result.Hosts.Hosts, RestResultHost{
			Ip:                 address.Network.String(),
			MacAddress:         address.MacAddress,
			ReversedMacAddress: ReverseMacAddress(address.MacAddress),
			Interface:          address.Interface,
			Version:            address.Version(),
			Scope:              address.Scope(),
			Kind:               address.Kind,
			Running:            address.Running,
			Main:               address.Main,
		})
	}
	for _, listenerConfiguration := range d.conf.listenersConfiguration {
		result.Listeners.Listeners = append(result.Listeners.Listeners, RestResultListenerConfiguration{Type: listenerConfiguration.nature, Port: listenerConfiguration.port, Active: listenerConfiguration.active})
	}

	for _, commandConfiguration := range d.conf.Commands {
		result.Commands.Commands = append(result.Commands.Commands, RestResultCommandConfiguration{Type: commandConfiguration.CommandType, Operation: commandConfiguration.Operation, Command: commandConfiguration.Command, IsDefault: commandConfiguration.IsDefault, Sensitive: commandConfiguration.Sensitive, Comment: commandConfiguration.Comment})
	}

	for _, pending := range d.Pending() {
		result.Pending.Operations = append(result.Pending.Operations, RestResultPendingOperation{Operation: pending.Operation, Due: pending.Due.Format(time.RFC3339), Origin: pending.Origin.Source})
	}
	if last := d.Last(); last != nil {
		result.LastOperation = &RestResultLastOperation{Operation: last.Operation, Time: last.Time.Format(time.RFC3339), Status: last.Status, Origin: last.Origin.Source}
	}

	return d.renderResult(c, http.StatusOK, result)
}

// newHTTPHandler registers all routes. ctx is the one of the daemon (and not of a request), quit stops the daemon
func (d *Daemon) newHTTPHandler(ctx context.Context, quit func()) *echo.Echo {
	e := echo.New()
	routes := []string{}
	// A route registered twice is replaced by the last one
	register := func(name string, handler echo.HandlerFunc) {
		route := "/" + name
		routes = append(routes, route)
		e.GET(route, handler)
	}

	// Has to be done before routing (= Pre, not Use), in order to have /sleep/ handled like /sleep
	e.Pre(middleware.RemoveTrailingSlash())

	// e.File("/", "public/index.html")
	// e.Static("/", "public")
	// e.Use(middleware.Gzip())

	hasOperation := func(name string) bool {
		return slices.ContainsFunc(d.conf.Commands, func(command CommandConfiguration) bool { return command.Operation == name })
	}

	if !d.conf.Auth.isEmpty() {
		e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
			authenticated := d.conf.Auth.authenticate(next)
			return func(c *echo.Context) error {
				// Clients need the certificate before being able to send their credentials safely. Path() is the registered route, not the URL.
				// A configured command having this name is not public
				if c.Path() == "/"+ROUTE_CERTIFICATE && !hasOperation(ROUTE_CERTIFICATE) {
					return next(c)
				}
				return authenticated(c)
			}
		})
	}

	register("", d.handleIndex)

	// N.B.: sleep operation is now registred through commands below
	for _, command := range d.conf.Commands {
		register(command.Operation, func(c *echo.Context) error {
			// Not from the URL : an operation may itself contain a "/"
			operation := command.Operation
			delay, err := requestedDelay(c)
			if err != nil {
				// Never executed immediately instead
				logger.Errorf("Operation [%s] not executed : %v", colorer.Red(operation), err)
				return d.renderResult(c, http.StatusBadRequest, &RestOperationResult{Operation: operation, Result: false})
			}
			result := &RestOperationResult{
				Operation: operation,
				Result:    d.TriggerAfter(ctx, httpOrigin(c.Request()), operation, delay),
			}
			return d.renderResult(c, http.StatusOK, result)
		})
	}

	if !hasOperation(ROUTE_CANCEL) {
		register(ROUTE_CANCEL, func(c *echo.Context) error {
			logger.Infof("Cancel command triggered (%s)", httpOrigin(c.Request()))
			return d.renderResult(c, http.StatusOK, &RestOperationResult{Operation: ROUTE_CANCEL, Result: d.CancelPending()})
		})
	}

	// Allows to check that the daemon is reachable, accepts the credentials and reacts, without executing anything
	if !hasOperation(ROUTE_NOOP) {
		register(ROUTE_NOOP, func(c *echo.Context) error {
			logger.Infof("Noop command triggered from [%s], nothing to execute", colorer.Green(c.Request().RemoteAddr))
			return d.renderResult(c, http.StatusOK, &RestOperationResult{Operation: ROUTE_NOOP, Result: true})
		})
	}

	if !hasOperation(ROUTE_CERTIFICATE) {
		register(ROUTE_CERTIFICATE, func(c *echo.Context) error {
			content := d.certificate.publicPEM()
			if content == nil {
				return c.String(http.StatusNotFound, "No self-signed authority on this host")
			}
			c.Response().Header().Set(echo.HeaderContentDisposition, `attachment; filename="sol-`+d.identity.Id+`.crt"`)
			return c.Blob(http.StatusOK, "application/x-x509-ca-cert", content)
		})
	}

	register(ROUTE_QUIT, func(c *echo.Context) error {
		result := &RestOperationResult{
			Operation: "quit",
			Result:    true,
		}
		logger.Infof("Quit command triggered (%s)", httpOrigin(c.Request()))
		// The response is still sent, as the HTTP server waits for the ongoing requests
		defer quit()
		return d.renderResult(c, http.StatusOK, result)
	})

	register(ROUTE_STATE_LOCAL_ONLINE, func(c *echo.Context) error {
		return c.String(http.StatusOK, "true")
	})

	register(ROUTE_STATE_LOCAL, func(c *echo.Context) error {
		result := &RestStateResult{
			Host:  "localhost",
			State: HOST_STATE_ONLINE,
		}
		return d.renderResult(c, http.StatusOK, result)
	})

	register(ROUTE_STATE_IP, func(c *echo.Context) error {
		// Cancelled if the client leaves, but also by the daemon : a ping may last longer than the time left to the requests when it stops
		pingCtx, cancel := context.WithCancel(c.Request().Context())
		defer cancel()
		defer context.AfterFunc(ctx, cancel)()
		result := pingIp(pingCtx, c.Param("ip"))
		return d.renderResult(c, http.StatusOK, result)
	})

	register(ROUTE_WOL, func(c *echo.Context) error {
		mac := c.Param("mac")
		logger.Infof("Now sending wol magic packet to MAC address [" + mac + "]")
		err := wakeOnLan(mac, d.conf.BroadcastIP)
		if err != nil {
			logger.Errorf("Error while sending magic packet to MAC address [%s] : %v", colorer.Red(mac), err)
		}
		result := &RestOperationResult{
			Operation: "wol",
			Result:    err == nil,
		}
		return d.renderResult(c, http.StatusOK, result)
	})

	dumpRoutes(routes)

	return e
}

// listenHTTP serves HTTPS if tlsConfig is not nil. onOpen is called in the background once the port is really open,
// and has to return when its context is cancelled
func (d *Daemon) listenHTTP(ctx context.Context, handler http.Handler, port int, tlsConfig *tls.Config, onOpen func(ctx context.Context, port int)) error {
	nature := LISTENER_HTTP
	if tlsConfig != nil {
		nature = LISTENER_HTTPS
	}
	if d.conf.Auth.isEmpty() {
		logger.Infof("%s starting on port [%s], without auth", nature, colorer.Green(port))
	} else {
		authAsString := ""
		if sulslices.IsSliceContainingValue(d.conf.Auth.modes(), AUTH_MODE_BASIC) {
			authAsString = ", login [" + colorer.Green(d.conf.Auth.Login) + "], " + colorer.Green(HidePassword(d.conf.Auth.Password)) + "]"
		}
		if sulslices.IsSliceContainingValue(d.conf.Auth.modes(), AUTH_MODE_KEY) {
			authAsString = ", key [" + colorer.Green(HidePassword(d.conf.Auth.Key)) + "]"
		}
		logger.Infof("%s starting on port [%s], with auth activated [%s]%s", nature, colorer.Green(port), colorer.Green(strings.Join(d.conf.Auth.modes(), ", ")), authAsString)
	}

	// The announcement has to be withdrawn before the end of the process, or if the server fails
	ctx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer background.Wait()
	defer cancel()

	// Not e.Start() : it handles SIGINT / SIGTERM by itself, whereas this is up to main()
	server := echo.StartConfig{
		Address:         ":" + strconv.Itoa(port),
		TLSConfig:       tlsConfig,
		HideBanner:      true,
		HidePort:        true,
		GracefulTimeout: HTTP_SHUTDOWN_TIMEOUT,
		// Only called once the port is really open
		ListenerAddrFunc: func(addr net.Addr) {
			if tcpAddr, ok := addr.(*net.TCPAddr); ok {
				background.Go(func() { onOpen(ctx, tcpAddr.Port) })
			}
		},
		// Otherwise written in JSON whatever the log level is. Frequent with HTTPS : clients refusing a self-signed certificate, for example
		BeforeServeFunc: func(server *http.Server) error {
			server.ErrorLog = slog.NewLogLogger(logger.handler, slog.LevelWarn)
			return nil
		},
		OnShutdownError: func(err error) { logger.Warningf("Some HTTP requests were interrupted : %v", err) },
	}
	return server.Start(ctx, handler)
}
