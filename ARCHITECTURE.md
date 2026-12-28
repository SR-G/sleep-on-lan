# Architecture

One process and one flat Go package. Listeners receive a trigger, a command is chosen from the configuration, and platform code executes it.

```
UDP packet --> listener_udp.go  -- reversed MAC is local? --> TriggerDefault --+
                                                                               +--> start (daemon.go) --> Runner --> ExecuteCommand (sleeper_<goos>.go)
HTTP GET ----> listener_http.go -- /<operation> ------------> Trigger ---------+
```

## Files

| File | Role |
| --- | --- |
| `sol.go` | Configuration file lookup, startup, signals, exit code |
| `daemon.go` | `Daemon`: starts and stops the listeners, triggers the commands (lookup, delay, duplicate protection) |
| `command_line.go` | Flags, `generate-configuration`, help and version, parsed with argweave from `main()`. |
| `configuration.go` | JSON model, defaults, validation |
| `listener_udp.go` | UDP loop, MAC extraction and matching |
| `listener_http.go` | Echo routes, XML/JSON output, ping, WoL sending |
| `sleeper_linux.go`, `sleeper_windows.go`, `sleeper_darwin.go` | Platform contract (below) |
| `utils_network.go` | Interfaces, magic packet encoding and sending |
| `utils_system.go` | `executeExternalCommand`, shared by all platforms, and `Execute`: run an external command |

## Startup

1. The first existing file wins: `--config`, then the platform paths (Linux and macOS: `/etc/sol.json`, `/etc/sleep-on-lan.json`), then `sol.json` beside the binary. With none, defaults apply. A missing `--config` file is not an error; lookup simply continues.
2. `loadConfiguration` runs `InitDefaultConfiguration`, `Load`, `RefineLogger`, `ApplyDefaults`, `Validate`. `ApplyDefaults` converts the listeners and adds the platform's default commands when none are configured; it never fails. `Validate` changes nothing and separates problems, which are logged as errors while the daemon still starts (listeners, delays, operation names, default command), from fatal errors (command types). Fatal errors, unknown log level included, are reported together with exit code 2. Errors that stop the daemon use `logger.Criticalf`, which ignores the log level. An unreadable or invalid JSON file stops at `Load`.
3. `main` creates a context cancelled by SIGINT or SIGTERM, and calls `Daemon.Run`, which runs each listener in its own goroutine.
4. `Run` returns once the context is cancelled or `/quit` is called (exit code 0), or, if `ExitIfAnyPortIsAlreadyUsed` is set, when a listener fails (exit code 1). It first closes the UDP sockets and leaves 2 seconds to the ongoing HTTP requests. Commands still waiting for their delay are dropped; running ones are neither interrupted nor awaited.

Only `main` ends the process: listeners return their errors. The configuration belongs to `Daemon` and does not change once it runs. The only remaining globals are `logger`, `colorer` and `Version`. Tests replace `Runner`, the only path to platform code.

## Platform contract

Files are selected by Go's `_<goos>.go` filename suffix. Each platform must define:

| Symbol | Purpose |
| --- | --- |
| `(*Configuration) RegisterDefaultCommand()` | Set `conf.Commands` when the user configured none |
| `RegisterPossibleConfigurationFileNames() []PossibleConfigurationFilename` | System-wide configuration paths |
| `ExecuteCommand(CommandConfiguration) error` | Run a command according to its type. The result is only logged by `start` (`daemon.go`) |

| | Default commands | Types supported |
| --- | --- | --- |
| Linux | `sleep` (`systemctl suspend`) | `external` |
| macOS | `sleep` (`/usr/bin/pmset sleepnow`) | `external` |
| Windows | `sleep` (default), `hibernate`, `shutdown` | `internal-dll`, `external` |

Any other target fails to compile on exactly these three symbols.

## Behaviour worth knowing

- **Ports:** a listener with a missing or invalid port (outside 1 to 65535) uses `DEFAULT_PORT_UDP` (9) or `DEFAULT_PORT_HTTP` (8009).
- **Trailing slashes are ignored:** `/sleep/` is the same as `/sleep`.
- **`/wol/:mac` only reports the sending:** `successful: true` means that the packet left, not that the host woke up. An invalid MAC or a send error gives `false`, still with status 200.
- **UDP matching is loose.** Bytes 6 to 11 are read, reversed and compared with local MACs. Neither the `FF` header nor the 16 repetitions are checked, so any packet of 12 bytes or more with the right bytes triggers the command.
- **Only interfaces that have an IP address count**, because `LocalNetworkMap` is keyed by address.
- **UDP runs only the default command**; HTTP reaches all of them.
- **A command never runs twice at the same time.** While it is waiting for its delay or running, other triggers for it are dropped, whether they come from UDP or HTTP (which then answers `successful: false`). Different commands do not block each other. A command that never ends can therefore not be triggered again.
- **Commands never block the UDP loop**, so packets do not pile up in the socket while one runs.
- **A packet read after the command has ended still triggers it again.** Many senders emit several packets, a recurring source of "goes back to sleep after waking" reports (#22, #59). `AvoidDualUDPSending` widens the protected window by its delay.
- `DelayBeforeCommands` applies to HTTP only, so the response can leave before the host sleeps; `AvoidDualUDPSending` applies to UDP only.
- `Execute` splits on whitespace with no shell: quotes, pipes and paths containing spaces do not work. It returns stdout and stderr together, which are logged if the command fails.
- HTTP listens on all interfaces, has no authentication by default, and uses GET for actions, `/quit` included.
