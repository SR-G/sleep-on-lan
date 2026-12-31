package main

const (
	COMMAND_TYPE_EXTERNAL     = "external"
	COMMAND_TYPE_SHELL        = "shell"        // same as external, but interpreted by the shell of the system
	COMMAND_TYPE_INTERNAL_DLL = "internal-dll" // windows only

	DEFAULT_COMMAND_SLEEP     = "sleep"     // all platforms
	DEFAULT_COMMAND_HIBERNATE = "hibernate" // windows only
	DEFAULT_COMMAND_SHUTDOWN  = "shutdown"  // windows only

	AUTH_MODE_NONE  = "none"
	AUTH_MODE_BASIC = "basic"
	AUTH_MODE_KEY   = "key"

	LISTENER_UDP   = "UDP"
	LISTENER_HTTP  = "HTTP"
	LISTENER_HTTPS = "HTTPS"

	DEFAULT_PORT_UDP   = 9    // used when a listener is configured without port
	DEFAULT_PORT_HTTP  = 8009 // used when a listener is configured without port
	DEFAULT_PORT_HTTPS = 8443 // used when a listener is configured without port
)
