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
| `certificate.go` | Certificate of the HTTPS listeners: signed by the own authority of the daemon, or files of the user |
| `origin.go` | What triggered a command: UDP, HTTP, the companion or Home Assistant |
| `discovery.go` | Identity of the host, mDNS announcement of the HTTP listener |
| `os_name.go` | Parsing of the operating system names, without any platform code |
| `sleeper_linux.go`, `sleeper_windows.go`, `sleeper_darwin.go` | Platform contract (below) |
| `local_address.go` | IP addresses of the host and their metadata (IP version, scope, kind of interface, main one) |
| `utils_network.go` | Interfaces, magic packet encoding and sending |
| `utils_system.go` | `executeExternalCommand` and `executeShellCommand`, shared by all platforms: run a command, without or with a shell |

## Startup

1. The first existing file wins: `--config`, then the platform paths (Linux and macOS: `/etc/sol.json`, `/etc/sleep-on-lan.json`), then `sol.json` beside the binary (`binaryFolders`: beside the symbolic link used to call it, if any, then beside the real file; never in the current folder when found through the `PATH`). With none, defaults apply. A missing `--config` file is fatal (exit code 2): falling back to another file or to the defaults could run unexpected commands.
2. `loadConfiguration` runs `InitDefaultConfiguration`, `Load`, `RefineLogger`, `ApplyDefaults`, `Validate`. `ApplyDefaults` converts the listeners and adds the platform's default commands when none are configured; it never fails. `Validate` changes nothing and separates problems, which are logged as errors while the daemon still starts (listeners, delays, operation names, default command, external commands without command line), from fatal errors (command types, shell commands without command line). Fatal errors, unknown log level included, are reported together with exit code 2. Errors that stop the daemon use `logger.Criticalf`, which ignores the log level. An unreadable or invalid JSON file stops at `Load`.
3. `main` creates a context cancelled by SIGINT or SIGTERM, and calls `Daemon.Run`, which runs each listener in its own goroutine.
4. `Run` returns once the context is cancelled or `/quit` is called (exit code 0), or, if `ExitIfAnyPortIsAlreadyUsed` is set, when a listener fails (exit code 1). It first closes the UDP sockets and leaves 2 seconds to the ongoing HTTP requests. Commands still waiting for their delay are dropped; running ones are neither interrupted nor awaited.

Only `main` ends the process: listeners return their errors. The configuration belongs to `Daemon` and does not change once it runs. The only remaining globals are `logger`, `colorer` and `Version`. Tests replace `Runner`, the only path to platform code.

## Discovery contract

Off by default. `listenHTTP` starts `announce` once its port is open (only the first HTTP listener is announced), and waits for it on stop, so that the announcement is withdrawn before the process ends. A failure is only a warning. The network and the clock are checked every 10 seconds, to announce the daemon again after a resume or a change of the announced interfaces and addresses (not of the other ones, as each docker container that starts or stops changes them).

Only interfaces that have a link, and are either `standard` or the main one, are announced (`announcedInterfaces`): clients, above all on the same computer, would otherwise use the address of a docker bridge. If there is none, all interfaces are announced. Each one is announced with its own addresses, at most one by type because `zeroconf` drops the first one when there are several (`announcedAddresses`).

The service is `_sleep-on-lan._tcp.local`. TXT records, on which clients rely: `txtvers=1`, `id`, `name`, `os`, `version`, `auth` (`none`, `basic`, `key` or `basic,key`), and `osname` if known. With an HTTPS listener whose port is really open (the announcement waits until each one is open or has failed, and uses the first one open): `https` (its port) and, only without files of the user, `certsha256` (SHA-256 of the DER authority, in hexadecimal). The announced port remains the HTTP one, and HTTPS alone is not announced. `os` is the Go name (`linux`, `windows`, `darwin`), to be used by programs; `osname` (`Arch Linux`, `Windows 11 Pro`, `macOS 15`) is only for display and also in `GET /`. They are public: never add commands or credentials.

`id` is also in `GET /`. It is the first available of:

1. `Id` in the configuration, if valid (it is used in DNS names, hence its restricted characters and length).
2. A keyed hash of the identifier of the operating system (`readMachineId`). That one must never be published, logged above `DEBUG` or returned: `machine-id(5)` asks for it to stay confidential.
3. A hash of the short host name and of the lowest manufacturer-assigned MAC address (containers, systems without machine-id). It changes if the host is renamed or if this network card is replaced.

The daemon never writes the identifier itself: only `generate-configuration` does. Changing how it is computed makes all hosts unknown to the clients.

## Platform contract

Files are selected by Go's `_<goos>.go` filename suffix. Each platform must define:

| Symbol | Purpose |
| --- | --- |
| `(*Configuration) RegisterDefaultCommand()` | Set `conf.Commands` when the user configured none |
| `RegisterPossibleConfigurationFileNames() []PossibleConfigurationFilename` | System-wide configuration paths |
| `readMachineId() (string, error)` | Raw identifier of the operating system: `/etc/machine-id`, `MachineGuid` (Windows registry), `IOPlatformUUID` (macOS). An error is not a problem, see [Discovery contract](#discovery-contract) |
| `readOsName() (string, error)` | Name of the operating system, for display: `os-release` file, Windows registry, `sw_vers` (macOS). It is public: no patch level. An error is not a problem |
| `shellCommand(string) (*exec.Cmd, error)` | Prepare a command line for the shell of the system, without running it: `/bin/sh -c`, or `cmd.exe /D /S /C` with a raw `CmdLine`, as `cmd.exe` does not understand Go's escaping |
| `releaseConsole(force bool)` | Called once, before the daemon starts, except with `--no-release-console`. Windows: leave the console when nobody can see it, or always with `force` (`--release-console`), so that its `conhost.exe` ends (see [Behaviour worth knowing](#behaviour-worth-knowing)). Does nothing elsewhere |
| `ExecuteCommand(CommandConfiguration) error` | Run a command according to its type. The result is only logged by `start` (`daemon.go`) |

| | Default commands | Types supported |
| --- | --- | --- |
| Linux | `sleep` (`systemctl suspend`) | `external`, `shell` |
| macOS | `sleep` (`/usr/bin/pmset sleepnow`) | `external`, `shell` |
| Windows | `sleep` (default), `hibernate`, `shutdown` | `internal-dll`, `external`, `shell` |

Any other target fails to compile on exactly these seven symbols.

## Behaviour worth knowing

- **On Windows, the console is released in session 0** (services, `SYSTEM` tasks), once no other process uses it: NSSM only leaves it after having started the daemon, and a shell opened through SSH must keep it. `--release-console` skips both conditions, `--no-release-console` keeps the console. The binary remains a console program, as a GUI one (`-H=windowsgui`) would display nothing in a terminal. Without console, the daemon can't receive the Ctrl+C sent by NSSM or WinSW to stop it: it is killed, so the announcement is not withdrawn and ongoing requests are cut.
- **Ports:** a listener with a missing or invalid port (outside 1 to 65535) uses `DEFAULT_PORT_UDP` (9), `DEFAULT_PORT_HTTP` (8009) or `DEFAULT_PORT_HTTPS` (8443).
- **HTTPS serves the same routes as HTTP.** Its certificate is loaded in `Run` before any listener starts, as the announcement describes it. If it can't be loaded, only the HTTPS listener fails, like for a port already used.
- **`sol-tls.pem` is never overwritten while it is valid or unreadable**, only once expired: clients may have pinned its fingerprint. It is the only file written by the running daemon, in `conf.directory`. Tests leave this field empty (nothing is written) or use a temporary folder.
- **`/certificate` is the only route without authentication**, as clients need the certificate before sending their credentials safely. It only returns the authority, never the key, nor the issued certificate, which clients receive at each connection and must not install. A configured command named `certificate` replaces it, and is not public.
- **`sol-tls.pem` only contains the authority. The certificate of the listeners is signed by it, and kept in memory:** another one, with its own key, at each start and 30 days before it expires (`renew`, called at each TLS connection). The authority can't be used directly, as Firefox refuses an authority as the certificate of a site. The issued one is valid for one year, as macOS refuses more than 825 days.
- **Both are sent during the TLS handshake**, as sleep-on-lan-companion and sleep-on-lan-homeassistant recognize a host by the fingerprint of its authority. They only accept an authority that is self-signed, with a path length of 0 and critical name constraints (names and addresses): keep these properties.
- **The authority contains the LAN addresses found when it was created**, and is not replaced if they change. As clients install it, its critical name constraints must always limit it to the names and addresses of the host.
- **The user's certificate files are checked at each TLS connection** and read again if their modification time has changed. The previous certificate is kept on error.
- **Trailing slashes are ignored:** `/sleep/` is the same as `/sleep`.
- **`/wol/:mac` only reports the sending:** `successful: true` means that the packet left, not that the host woke up. An invalid MAC or a send error gives `false`, still with status 200.
- **UDP matching is loose.** Bytes 6 to 11 are read, reversed and compared with local MACs. Neither the `FF` header nor the 16 repetitions are checked, so any packet of 12 bytes or more with the right bytes triggers the command. Only an all-zero MAC is always ignored: it would match the Windows tunnel interfaces (`00:00:00:00:00:00:00:e0`), as addresses are compared by prefix.
- **Only interfaces that have an IP address count**, because `LocalNetworkMap` is keyed by address.
- **UDP runs only the default command**; HTTP reaches all of them.
- **A command never runs twice at the same time.** While it is waiting for a configured delay or running, other triggers for it are dropped, whether they come from UDP or HTTP (which then answers `successful: false`). Different commands do not block each other. A command that never ends can therefore not be triggered again. Processes that it leaves in the background do not count: their output is dropped 2 seconds after its end (`OUTPUT_WAIT_DELAY`).
- **A requested delay (`?delay=`) never blocks other triggers**: a new one for the same command, UDP included, replaces it. Otherwise, "sleep in 2 hours" would disable `/sleep` for 2 hours. These commands are also dropped if the host was suspended meanwhile (more than one minute between two clock checks), so that a computer woken in the morning does not go back to sleep.
- **`/cancel`, `/noop` and `/certificate` give way to configured operations with the same name**, unlike the other built-in routes, as existing configurations may already use them.
- **Commands never block the UDP loop**, so packets do not pile up in the socket while one runs.
- **A packet read after the command has ended still triggers it again.** Many senders emit several packets, a recurring source of "goes back to sleep after waking" reports (#22, #59). `AvoidDualUDPSending` widens the protected window by its delay.
- **`Sensitive` and `Comment` change nothing in the daemon**: they are only returned by `GET /`, for the clients. A sensitive command is not protected.
- `LastOperation` in `GET /` never contains the error, which may include the output of the command.
- **`Origin` is declarative**: the companion and the Home Assistant integration are recognized by their `User-Agent`, so never base a permission on it. The address of the sender is only logged, not returned by `GET /`, which may be public.
- `/wol/:mac` sends to the broadcast address of each local network, unless `BroadcastIP` is set.
- `DelayBeforeCommands` applies to HTTP only, so the response can leave before the host sleeps; `AvoidDualUDPSending` applies to UDP only.
- `Execute` splits on whitespace with no shell: quotes, pipes and paths containing spaces do not work. This must not change for `external`, as existing commands may contain characters that are special for a shell: the `shell` type exists for that. Its command line only comes from the configuration: never insert anything from a request into it. `Execute` returns stdout and stderr together, which are logged if the command fails.
- HTTP and HTTPS listen on all interfaces, have no authentication by default (`Auth` accepts a login and password, a key in the `Authorization: Bearer` header, or both), and use GET for actions, `/quit` included.
