package main

const (
	COMMAND_TYPE_EXTERNAL     = "external"
	COMMAND_TYPE_INTERNAL_DLL = "internal-dll"

	DEFAULT_COMMAND_SLEEP     = "sleep"     // both windows and linux
	DEFAULT_COMMAND_HIBERNATE = "hibernate" // windows only
	DEFAULT_COMMAND_SHUTDOWN  = "shutdown"  // windows only

	LISTENER_UDP  = "UDP"
	LISTENER_HTTP = "HTTP"
)
