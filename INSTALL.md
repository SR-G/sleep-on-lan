# Installation

How to download Sleep-On-LAN and start it automatically on each system. Its configuration is described in the [README](README.md#configuration).

- [Download](#download)
- [Under windows](#under-windows)
  - [With the Task Scheduler (no extra tool)](#with-the-task-scheduler-no-extra-tool)
  - [With WinSW](#with-winsw)
  - [With NSSM](#with-nssm)
  - [Console and stop of the service](#console-and-stop-of-the-service)
  - [Under old windows versions](#under-old-windows-versions)
- [Under Linux](#under-linux)
  - [Port \& rights on processes](#port--rights-on-processes)
  - [Daemonization](#daemonization)
- [Under macOS](#under-macos)
  - [Download or build](#download-or-build)
  - [Start automatically](#start-automatically)
  - [Notes about macOS](#notes-about-macos)
- [Firewall](#firewall)

## Download

Grab the latest release or snapshot : https://github.com/SR-G/sleep-on-lan/releases/

Releases starting with 2.0.0 provide one file per platform (instead of a single ZIP for all of them) :

| System | Files |
| --- | --- |
| Linux | `sol-linux-amd64`, `sol-linux-386`, `sol-linux-arm64`, `sol-linux-arm` (binaries) |
| Windows 10/11, Windows Server 2016 or later | `sol-windows-amd64.zip`, `sol-windows-386.zip` |
| Windows 7, 8, 8.1, Windows Server 2008 R2, 2012, 2012 R2 (experimental, see [Under old windows versions](#under-old-windows-versions)) | `sol-windows7-amd64.zip` (64-bit), `sol-windows7-386.zip` (32-bit) |
| macOS (experimental, see [Under macOS](#under-macos)) | `sol-darwin-arm64.tar.gz` (Apple Silicon), `sol-darwin-amd64.tar.gz` (Intel) |

Under linux, rename the downloaded file to `sol`, the name used in this documentation, and make it executable with `chmod +x sol`.

The windows and macOS archives contain the binary (`sol.exe` or `sol`), a default configuration (`sol.json`) and the files needed to start it automatically (see the chapter of your system below).

## Under windows

The Sleep-On-Lan process may be run manually or, for convenience, started automatically in the background. All these solutions are equivalent for the daemon, use the one that you prefer :

| Solution | Extra tool | Logs |
| --- | --- | --- |
| [Task Scheduler](#with-the-task-scheduler-no-extra-tool) | None | Not kept |
| [WinSW](#with-winsw) (service) | One file, and the .NET Framework for its smallest version | In a file |
| [NSSM](#with-nssm) (service) | One file. Its last stable version is from 2014 | In a file, once configured |

### With the Task Scheduler (no extra tool)

The Task Scheduler is part of windows, and nothing else remains in memory than `sol.exe`.

1. Extract `sol-windows-amd64.zip` and move the files where you want to keep them, e.g. `C:\Tools\SleepOnLan`.
2. Run `sol.exe` once by hand, allow it through the Windows firewall when prompted, then close it.
3. Open PowerShell as administrator (type `powershell` in the Start menu, then press `Ctrl+Shift+Enter`).
4. Run (adjust the path):

<pre>$exe = 'C:\Tools\SleepOnLan\sol.exe'
$action = New-ScheduledTaskAction -Execute $exe -WorkingDirectory (Split-Path $exe)
$trigger = New-ScheduledTaskTrigger -AtStartup
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) `
    -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1) `
    -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
Register-ScheduledTask -TaskName 'SleepOnLan' -Action $action -Trigger $trigger `
    -Settings $settings -User 'SYSTEM' -RunLevel Highest
Start-ScheduledTask -TaskName 'SleepOnLan'
</pre>

Removal :

<pre>Unregister-ScheduledTask -TaskName 'SleepOnLan' -Confirm:$false
</pre>

### With WinSW

[WinSW](https://github.com/winsw/winsw) (Windows Service Wrapper) runs the Sleep-On-Lan process as a service, configured with a file. It is not included in the archive.

1. Extract `sol-windows-amd64.zip` and move the files where you want to keep them, e.g. `C:\Tools\SleepOnLan`.
2. Download WinSW 2.x from its [releases](https://github.com/winsw/winsw/releases) : `WinSW.NET462.exe` is the smallest one, and needs the .NET Framework 4.6.2 or later (included in up-to-date versions of Windows 10 and 11, to be installed on older ones). `WinSW-x64.exe` needs nothing else, but is much bigger.
3. Rename it to `sol-service.exe`, and put it in the `winsw` folder of the archive, next to [sol-service.xml](resources/script/windows/winsw/sol-service.xml). There is no path to adjust, as long as `sol.exe` stays in the parent folder. Both `sol-service` files must have the same name.
4. In this `winsw` folder, from a console opened as administrator :

<pre>sol-service.exe install
sol-service.exe start
</pre>

Removal :

<pre>sol-service.exe stop
sol-service.exe uninstall
</pre>

- The logs of the daemon are in `sol-service.err.log`, in the same folder. The ones of WinSW itself are in `sol-service.wrapper.log`.
- The service is started again 10 seconds after a failure, but not after `/quit`.
- The service is named `SleepOnLan`, like with the NSSM scripts below : remove the NSSM one first if you replace it.

Reference : [configuration file of WinSW](https://github.com/winsw/winsw/blob/v2/doc/xmlConfigFile.md)

### With NSSM

[NSSM](https://nssm.cc/) (the Non-Sucking Service Manager) also runs the Sleep-On-Lan process as a service. It is not included in the archive.

1. Extract `sol-windows-amd64.zip` and move the files where you want to keep them, e.g. `C:\Tools\SleepOnLan` : the service no longer starts if they are moved later.
2. Download [NSSM](https://nssm.cc/download), and put its `nssm.exe` (from the `win64` folder) in the `nssm` folder of the archive. The one found through the `PATH` is used otherwise.
3. In this `nssm` folder, right click on the needed [script](resources/script/windows/nssm/) > Run as administrator :

| Script | Effect |
| --- | --- |
| `service-windows-install.bat` | Installs and starts the service, named `SleepOnLan` |
| `service-windows-configure-external-log-file.bat` | Optional : writes the logs in `sleep-on-lan.log`, in the same folder, and restarts the service |
| `service-windows-remove.bat` | Stops and removes the service |

These scripts contain no path to adjust, as long as `sol.exe` stays in the parent folder.

If a service installed in another way does not start on Windows 10 or later, with `exited with return code 3221225794` in the Event Viewer, this is a [known problem of NSSM 2.24](https://nssm.cc/download) ([#8](https://github.com/SR-G/sleep-on-lan/issues/8)). Either use its pre-release `2.24-101` or a newer one, or run this command as administrator (the installation script already does it), then start the service again :

<pre>nssm.exe set SleepOnLan AppNoConsole 1
</pre>

NSSM starts the daemon again when it exits, even after `/quit`.

Reference : [nssm](https://nssm.cc/usage)

### Console and stop of the service

When started by one of these solutions, the daemon releases its console a few moments after its start, so that no `conhost.exe` process remains. It can then no longer receive the Ctrl+C sent by WinSW or NSSM to stop it : stopping the service ends the process abruptly (after a few seconds with NSSM).

If this does not suit your situation, add one of these parameters to the command line of the daemon :

| Parameter | Effect |
| --- | --- |
| `--no-release-console` | The console is never released : the `conhost.exe` process remains, and the daemon can receive Ctrl+C |
| `--release-console` | The console is always released, immediately, even when the daemon is started by hand or by a task of a regular user. In a terminal, nothing more is then displayed, errors included, and Ctrl+C no longer stops the daemon : redirect the logs to a file (`2> sol.log`) to keep them |

They have no effect on Linux and macOS.

### Under old windows versions

`go`, the language used by this project, no longer supports the versions older than Windows 10 and Windows Server 2016. For them, use the `sol-windows7-*` archives : same program, same features, but built with [go-legacy-win7](https://github.com/thongtech/go-legacy-win7), an unofficial version of `go`. On Windows 10 or later, prefer the regular archives.

This is experimental, as it has not been tested on these systems yet : please report in the [issues](https://github.com/SR-G/sleep-on-lan/issues) whether it works for you, with your exact version of Windows.

On Windows 7 and Windows Server 2008 R2, the PowerShell commands of the [Task Scheduler](#with-the-task-scheduler-no-extra-tool) section do not exist : use [WinSW](#with-winsw) or [NSSM](#with-nssm) instead.

Alternatively, you can still use older versions (like 1.1.1) on Windows 7. It will still be compatible with [sleep-on-lan-companion](http://github.com/SR-G/sleep-on-lan-companion) (but with a few less features, like no HTTPS, etc.) and not with the [home-assistant integration](http://github.com/SR-G/sleep-on-lan-homeassistant) (which require mDNS discovery added with 2.0.0).

## Under Linux

### Port & rights on processes

The Sleep-On-Lan process must use (usually) port 9 (see [Configuration](README.md#configuration) if you need another port or if you need to listen to several UDP ports).

Thus the process has either to be ran as `root`, either has to have the authorization to start on ports &lt; 1024.

The following example allows the process to run on ports &lt; 1024 on recent Linux kernels (for example on ubuntu) :

<pre>sudo setcap 'cap_net_bind_service=+ep' /path/to/sol_binary
nohup /path/to/sol_binary &gt; /var/log/sleep-on-lan.log 2&gt;&1 &
</pre>

So to summarize : if you are facing the error inside logs `listen udp :9: bind: permission denied`, you either need to run the program as root, either to apply the proper setcap permission.

On Linux, the `/state/ip/:ip` endpoint also needs the right to send pings, otherwise it always returns `unknown`. When not running as `root`, grant both permissions at once (each `setcap` call replaces the previous one) :

<pre>sudo setcap 'cap_net_bind_service,cap_net_raw=+ep' /path/to/sol_binary
</pre>

### Daemonization

You may of course daemonize the process or launch it through an external monitor : 
- [monit](http://mmonit.com/monit/) 
- [supervisor](http://supervisord.org/introduction.html)
- [systemctl](https://www.freedesktop.org/software/systemd/man/systemctl.html)
  1. Create the file `/etc/systemd/system/sleep-on-lan.service` with the following content (adjust the path accordingly to your installation)
      ```
      [Unit]
      Description=Sleep-On-LAN daemon

      [Service]
      User=root
      WorkingDirectory=/home/applications/sleep-on-lan
      ExecStart=/home/applications/sleep-on-lan/sol
      Restart=always

      [Install]
      WantedBy=multi-user.target
      ```
  2. Refresh configuration, activate service at runtime and start it : 
      ```bash
      systemctl daemon-reload
      systemctl enable sleep-on-lan.service
      systemctl start sleep-on-lan.service
      ```
  3. Logs are then found in a regular way inside `journalctl` (`journalctl -xe`, ...)

## Under macOS

macOS support is **experimental** : please report on [issue #78](https://github.com/SR-G/sleep-on-lan/issues/78) whether it works for you.

### Download or build

Download the archive matching your Mac (see [Download](#download)) and extract it, or build the binary. With [go](https://go.dev/dl/) installed (go 1.26 requires macOS 12 or later, go 1.27 requires macOS 13 or later), from a clone of this repository :

```bash
cd src
go build -o sol .
```

To build from another system, add `GOOS=darwin` and either `GOARCH=arm64` (Apple Silicon) or `GOARCH=amd64` (Intel) before `go build`. A binary downloaded from the internet may be blocked by macOS until you run `xattr -d com.apple.quarantine sol`.

### Start automatically

Install it as a daemon with the provided [launchd file](resources/script/darwin/sleep-on-lan.plist), from the extracted folder (if you built the binary, copy the launchd file next to it first) :

```bash
sudo mkdir -p /usr/local/bin
sudo install -m 755 sol /usr/local/bin/sol
sudo install -o root -g wheel -m 644 sleep-on-lan.plist /Library/LaunchDaemons/sleep-on-lan.plist
sudo launchctl bootstrap system /Library/LaunchDaemons/sleep-on-lan.plist
```

An optional configuration may be stored under `/etc/sol.json`, for example the provided one (`sudo install -m 644 sol.json /etc/sol.json`, before the `launchctl` command). Logs are written in `/var/log/sleep-on-lan.log`.

Use a daemon (`/Library/LaunchDaemons`) and not an agent (`LaunchAgents`) : since macOS 15, agents need an extra "Local Network" permission to receive the magic packets.

Removal :

```bash
sudo launchctl bootout system/sleep-on-lan
sudo rm /Library/LaunchDaemons/sleep-on-lan.plist
```

### Notes about macOS

- The MAC address to reverse is the one displayed in the logs at start. On Wi-Fi, it may change if "Private Wi-Fi Address" is enabled for the network.
- If the macOS firewall is enabled, incoming connections have to be allowed for `sol`.

## Firewall

If Sleep-on-LAN cannot be triggered remotely, but the service is running and the ports are open, a firewall may be in the way. Incoming traffic has to be allowed on the ports of the `Listeners`, by default :

| Port | Needed for |
| --- | --- |
| UDP `9` | Magic packets |
| TCP `8009` | REST services (HTTP) |
| TCP `8443` | REST services (HTTPS), if there is an `HTTPS` listener |
| UDP `5353` | `Discovery`, if active |

If needed, in that case, on Windows, add the corresponding rules to _Windows Defender_. On Linux, depending on the firewall in use (only keep the ports that you need) :

```bash
# ufw (Ubuntu, Debian...)
sudo ufw allow 9/udp
sudo ufw allow 8009/tcp

# firewalld (Fedora, RHEL, openSUSE...)
sudo firewall-cmd --permanent --add-port=9/udp --add-port=8009/tcp
sudo firewall-cmd --reload
```
