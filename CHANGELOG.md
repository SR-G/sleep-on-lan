# Changelog

Main changes of each version, for the users. The section matching the version is published in the GitHub release, so use full URLs for links.

## 2.0.0

Several dependency upgrades, optimizations or small fixes added, hence a new version. Also preparation of the features needed for the upcoming sleep-on-lan-companion (a traybar that will allow to manage (wake, sleep) all computers running sleep-on-lan) and home-assistant integration).

### Project Structure

- Regarding release, there is now one download per platform, instead of a single ZIP for all of them. Linux downloads are bare binaries, to be renamed to `sol` : see [Download](https://github.com/SR-G/sleep-on-lan/blob/master/INSTALL.md#download).
- Previous existing `sol.json` files remain valid.
- The `sol-windows-*` downloads now need Windows 10/11 / Windows Server 2016 or later, due to the upgrade of the `go` toolchain. For older versions, use the `sol-windows7-*` ones (see below).
- When the daemon can't start (configuration errors, or port already used with `ExitIfAnyPortIsAlreadyUsed`), the exit code is no longer `0`.
- The daemon no longer starts if the file given with `--config` does not exist. Previously, it silently used another configuration file, or the default values : check the path used by your service.
- Configurations created by `generate-configuration` now contain a random key (case-sensitive), which HTTP requests then need. Existing files, and daemons without configuration file, are not concerned.
- `BroadcastIP` is now empty by default : `/wol/<mac>` uses the broadcast address of each local network, instead of `192.168.255.255`, which does not work on most of them. If your `sol.json` contains this value, empty it to benefit from this.
- `/state/ip/<ip>` returns `unknown` instead of `offline` when the ping can't be sent (missing rights, for example).

### New

- Experimental macOS support, for Apple Silicon and Intel : please report on [#78](https://github.com/SR-G/sleep-on-lan/issues/78) whether it works for you.
- Experimental 2.0.0 downloads for Windows 7, 8, 8.1 and Windows Server 2008 R2, 2012, 2012 R2 (`sol-windows7-amd64.zip` and `sol-windows7-386.zip`), with the same features. They are built with [go-legacy-win7](https://github.com/thongtech/go-legacy-win7), an unofficial version of `go`, and have not been tested on these systems yet : please report in the [issues](https://github.com/SR-G/sleep-on-lan/issues) whether they work for you.
- Optional authentication with a simple key (`Auth.Key`), sent in the `Authorization: Bearer <key>` header.
- Optional HTTPS (`HTTPS:8443` in `Listeners`), with a certificate created automatically, or your own one (`TLS`), for example from Let's Encrypt. The automatic one is signed by an authority created for this host only, that clients can download from `/certificate`, without authentication, and install once (browsers, Firefox included, then no longer display a warning) : see [HTTPS](https://github.com/SR-G/sleep-on-lan#https).
- Optional discovery (`Discovery.Active`, off by default) : the daemon announces itself on the local network through mDNS, for sleep-on-lan-companion. The addresses of docker networks and virtual machines are not announced.
- Each host has a stable identifier, used by sleep-on-lan-companion. It is computed, or defined through `Id`. As `generate-configuration` writes it, empty it before copying the file to another host.
- The origin of the commands (`udp`, `http`, `companion` or `homeassistant`) is on the index page, for the last command and the pending ones. The logs also contain the IP address of the sender.
- Delayed commands (`/sleep?delay=30m`), that can be dropped with `/cancel`.
- `/noop` endpoint, which executes nothing, to check that a daemon is reachable and reacts.
- New type of command, `shell`, interpreted by `/bin/sh` (Linux, macOS) or `cmd.exe` (Windows) : quotes, paths containing spaces, variables, `&&`, pipes and redirections then work ([#56](https://github.com/SR-G/sleep-on-lan/issues/56)). The behaviour of the `external` type does not change.
- Commands may be flagged as `Sensitive` (sleep-on-lan-companion then asks for a confirmation), and described with a `Comment`.
- The name of the operating system (`Arch Linux`, `Windows 11 Pro`, `macOS 15`...) is on the index page and in the discovery announcement.
- The index page also displays the identifier, name and system of the host, the pending commands, and the last executed command with its status.
- The index page and the startup logs describe each IP address : interface, IP version, scope, kind (`docker`, `vpn`...), whether the interface has a link, and whether it is the main address.
- Binary for 32-bit x86 Linux ([#55](https://github.com/SR-G/sleep-on-lan/issues/55)).
- Results are in JSON when the request has an `Accept: application/json` header, like with `?format=JSON`.
- HTTP endpoints work with or without a trailing slash (`/sleep` and `/sleep/`).
- `/wol/<mac>` also accepts MAC addresses written with dashes (`aa-bb-cc-dd-ee-ff`).
- More configuration mistakes are reported at startup : no default command or several ones, duplicated operations, operations named like a built-in route, invalid ports, invalid delays, unknown `HTTPOutput`, external commands without `Command` (which put the computer to sleep, whatever their name is).
- Commands containing a `%` are correctly displayed in the startup logs.
- `LogLevel` may be written in lower case.
- When the MAC address of a UDP packet does not match any local address, the logs now say that the packet is ignored ([#68](https://github.com/SR-G/sleep-on-lan/issues/68)).
- `/state/ip/<ip>` answers as soon as the host replies to a ping, instead of after 2 seconds.
- A command is never executed twice at the same time : while it is waiting or running, other requests for it are ignored (and the HTTP result is `false`).
- Documentation to start the program with the Windows Task Scheduler, without any extra tool.
- Documentation to hibernate by default on Windows, instead of sleeping, with the built-in command or with PsShutdown ([#57](https://github.com/SR-G/sleep-on-lan/issues/57)) : see [Hibernate or sleep on windows](https://github.com/SR-G/sleep-on-lan/blob/master/README.md#hibernate-or-sleep-on-windows).
- Configuration file (`winsw/sol-service.xml`, in the Windows archives) and documentation to run the program as a service with [WinSW](https://github.com/winsw/winsw), as an alternative to NSSM.
- In the Windows archives, the NSSM scripts are now in a `nssm` folder, and no longer contain any path to adjust. The installation script also starts the service, and avoids the start failure of NSSM 2.24 on Windows 10 or later ([#8](https://github.com/SR-G/sleep-on-lan/issues/8)).
- The documentation is now split : [installation](https://github.com/SR-G/sleep-on-lan/blob/master/INSTALL.md) on each system, and [usages](https://github.com/SR-G/sleep-on-lan/blob/master/USAGES.md) with other programs (Home Assistant, openHAB, curl...). It also explains how to solve the services that do not start with NSSM 2.24 on Windows 10 or later ([#8](https://github.com/SR-G/sleep-on-lan/issues/8)).
- On Windows, the daemon no longer keeps a `conhost.exe` process when started by a service (NSSM) or by a task of the `SYSTEM` user, which saves memory ([#51](https://github.com/SR-G/sleep-on-lan/issues/51)). Stopping the service then ends the process abruptly (after a few seconds with NSSM), as it no longer receives Ctrl+C. Nothing changes when it is started by hand. Use `--no-release-console` to always keep the console, or `--release-console` to always release it : see [Console and stop of the service](https://github.com/SR-G/sleep-on-lan/blob/master/INSTALL.md#console-and-stop-of-the-service).

### Fixed

- UDP packets that are too short to be magic packets no longer put the computer to sleep ([#52](https://github.com/SR-G/sleep-on-lan/pull/52)).
- UDP packets filled with zeros no longer put the computer to sleep, which could happen on Windows with a tunnel interface (Teredo, for example).
- The reason why the daemon can't start, or stops on an error, is always written on stderr, even when `LogLevel` is `OFF`.
- `sol.json` is now found next to the binary when `sol` is started through the `PATH`. Previously, it was searched in the current folder, which is no longer used : if you relied on it, give the file with `--config`.
- A command that leaves a process running in the background (a script starting another program, for example) is now considered as ended, and can be triggered again. Such a process should redirect its own output, which is no longer read 2 seconds after the end of the command.
- Requests containing line breaks (in `/wol/<mac>`, for example) can no longer add forged lines to the logs. Each log is now on a single line, the output of failed commands included (line breaks are written `\n`).
- When a command fails, its error output (stderr) is now in the logs, on Windows too.
- `UDP` and `HTTP` listeners declared without a port now use the documented ones (9 and 8009) instead of a random one.
- `/wol/<mac>` returns `false` when the packet could not be sent, instead of always `true`.
- An invalid delay in the configuration is replaced by the default one, instead of removing the delay (the computer could then sleep before the HTTP response was sent).
- `/quit`, or the end of the service, no longer cuts an ongoing `/state/ip/<ip>` request : the ping stops, and the answer is `unknown`. It also stops when the client leaves.
- JSON and XML results are sent with the right content type.
- Operations containing a sub-`/` can be triggered through HTTP.
- When the configuration file can't be read (missing rights, for example), the error now contains the reason and the name of the file, instead of only `invalid argument`.
- A `sol.json` saved as "UTF-8 with BOM", like some Windows editors do, no longer prevents the daemon from starting.
- `sol generate-configuration > sol.json` creates a valid file : the introduction sentence is now written on stderr, and no longer before the JSON.
- `generate-configuration` includes the default commands on Windows.
- `generate-configuration` returns the exit code `1` when the file already exists or can't be written, instead of `0`.
- The HTTP password is no longer written in clear text in the `DEBUG` logs.
- On Windows, a sleep, hibernate or shutdown refused by the system is now logged as an error, with its reason. So is an `internal-dll` command whose operation is not `sleep`, `hibernate` or `shutdown`, which was silently ignored.

### Under the hood

- All dependencies upgraded, unmaintained ones replaced, unit tests added, and releases built by GitHub Actions with a `checksums.txt` file.
