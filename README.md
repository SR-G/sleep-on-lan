# Sleep-On-LAN (SOL)

- [Sleep-On-LAN (SOL)](#sleep-on-lan-sol)
  - [Principle](#principle)
  - [Usage](#usage)
    - [Sleep through UDP](#sleep-through-udp)
    - [Sleep through REST service](#sleep-through-rest-service)
  - [Configuration](#configuration)
    - [HTTPS](#https)
      - [With a self-signed certificate (default)](#with-a-self-signed-certificate-default)
      - [Install the authority on a client](#install-the-authority-on-a-client)
      - [With your own certificate (Let's Encrypt...)](#with-your-own-certificate-lets-encrypt)
  - [Installation](#installation)
    - [Under windows](#under-windows)
      - [Under old windows versions](#under-old-windows-versions)
      - [With the Task Scheduler (no extra tool)](#with-the-task-scheduler-no-extra-tool)
      - [With NSSM](#with-nssm)
    - [Under Linux](#under-linux)
      - [Port \& rights on processes](#port--rights-on-processes)
      - [Daemonization](#daemonization)
    - [Under macOS](#under-macos)
      - [Download or build](#download-or-build)
      - [Start automatically](#start-automatically)
      - [Troubleshooting](#troubleshooting)
  - [Miscellaneous](#miscellaneous)
    - [Available commands](#available-commands)
    - [Generate a default configuration](#generate-a-default-configuration)
    - [Troubleshooting](#troubleshooting-1)
    - [Logs](#logs)
    - [Standalone sleep on lan under windows](#standalone-sleep-on-lan-under-windows)
    - [Other similar projects](#other-similar-projects)
    - [Home Assistant](#home-assistant)
    - [OpenHab v2 configuration](#openhab-v2-configuration)
  - [Development](#development)
    - [Regular operations](#regular-operations)
    - [Release procedure](#release-procedure)
    - [TODO](#todo)


## Principle

Wake-on-LAN is a standard low-level protocol implemented in various hardware. At this time, there is not standard to make the opposite and send a computer in sleep mode.

This project allows a windows, linux or macOS box to be put into sleep from any other device. 

It works with the exact same magic packet than for Wake-On-LAN, the only difference is that the MAC address has to be written in reverse order.

Technically, you have to run a little daemon (the `sleep-on-lan` program) on your computer, server, NAS, ... that will listen the same Wake-On-LAN port and send the computer in sleep mode when the reversed MAC address received matches a local address. Additionnaly, it can also be triggered through a REST endpoint (with something like `curl`). Executed commands are fully customizable.

Written in `go`, the code shoud run on linux, windows and macOS platforms (macOS support is experimental, see [Under macOS](#under-macos)).

## Usage

Grab the latest release or snapshot : https://github.com/SR-G/sleep-on-lan/releases/

Releases starting with 2.0.0 provide one file per platform (instead of a single ZIP for all of them) :

| System | Files |
| --- | --- |
| Linux | `sol-linux-amd64`, `sol-linux-386`, `sol-linux-arm64`, `sol-linux-arm` (binaries) |
| Windows 10/11, Windows Server 2016 or later | `sol-windows-amd64.zip`, `sol-windows-386.zip` |
| Windows 7, 8, 8.1, Windows Server 2008 R2, 2012, 2012 R2 (experimental, see [Under old windows versions](#under-old-windows-versions)) | `sol-windows7-amd64.zip` (64-bit), `sol-windows7-386.zip` (32-bit) |
| macOS (experimental, see [Under macOS](#under-macos)) | `sol-darwin-arm64.tar.gz` (Apple Silicon), `sol-darwin-amd64.tar.gz` (Intel) |

Under linux, rename the downloaded file to `sol`, the name used in this documentation, and make it executable with `chmod +x sol`.

The windows and macOS archives contain the binary (`sol.exe` or `sol`), a default configuration (`sol.json`) and the files needed to start it automatically (see [Installation](#installation)).

No configuration file is needed to start. To customize one, use the [configuration examples](resources/configuration/default/) or [generate it](#generate-a-default-configuration).

### Sleep through UDP

Just send a regular wake-on-lan command but with a reversed MAC address. Thus, the same wake-on-lan tools may be used for both wake and sleep operations (python wake-on-lan script, OpenHab WoL plugin, Android applications, and so on).

Provided you are using a wake-on-lan script like this one : [wake-on-lan python script](https://github.com/jpoliv/wakeonlan) (available as a debian package for example), you may use :

<pre>wakeonlan c4:d9:87:7a:78:35 192.168.255.255 // regular mac address, will wake an asleep computer
wakeonlan 35:78:7a:87:d9:c4 192.168.255.255 // reversed mac address, will trigger the UDP listener of the sleep-on-lan process and will thus remotely sleep the computer
</pre>

### Sleep through REST service

If this HTTP listener is activated, the Sleep-On-Lan process then exposes a few REST services, for example :

<pre>http://127.0.0.1:8009/                               // index page, shows the host (id, name, system), local IP / mac, commands, pending commands and last executed one
http://127.0.0.1:8009/sleep                          // remotely sleep this computer through this URL
http://127.0.0.1:8009/sleep?delay=30m                // same thing, but in 30 minutes
http://127.0.0.1:8009/cancel                         // drops the commands that are still waiting for their delay
http://127.0.0.1:8009/noop                           // does nothing, to check that the daemon is reachable and reacts
http://127.0.0.1:8009/certificate                    // downloads the self-signed authority of the HTTPS listener, without authentication
http://127.0.0.1:8009/quit                           // sleep-on-lan will be exited
http://127.0.0.1:8009/wol/c4:d9:87:7a:78:35          // sends a wake-on-lan magic packet on the network to the provided mac address
http://127.0.0.1:8009/state/local                    // will output the local state of that server, in order to remotely knows if the server is alive or not
http://127.0.0.1:8009/state/local/online             // same thing, but only outputs the text "true"
http://127.0.0.1:8009/state/ip/:ip                   // will output the local state of a remoter server for which IP is provided
</pre>

(all available endpoints are displayed in the logs of the process when it starts)

All endpoints work with or without a trailing slash (`/sleep` and `/sleep/` are the same).

Any command accepts a `delay` (`90s`, `30m`, `1h30m`... up to 24 hours) :

- An invalid delay gives an HTTP status `400`, and nothing is executed.
- The index page lists the delayed commands under `Pending`, and `/cancel` drops them (the result is `false` if there was nothing to cancel).
- Triggering the same command again, through HTTP or UDP, replaces the delayed one.
- Delayed commands are forgotten if the computer is suspended in the meantime, or if the daemon is restarted.
- Versions older than 2.0.0 ignore this parameter and execute the command immediately.

`/noop` executes nothing, but needs the same authentication as the other endpoints (only `/certificate` needs none, see [HTTPS](#https)) : use it to validate the network, the credentials and the daemon at once.

Each local IP address is described on the index page (and in the logs at startup) :

| Field | Values |
| --- | --- |
| `Interface` | Name of the network interface |
| `Version` | `ipv4`, `ipv6` |
| `Scope` | `loopback`, `link-local`, `private`, `public` |
| `Kind` | `loopback`, `docker`, `vpn`, `virtual` (virtual machines, other containers), or `standard` for everything else. Guessed, mostly from the name of the interface |
| `Running` | `false` if the interface has no link (no cable, no running container...) |
| `Main` | `true` for the address used by default to reach other networks : at most one in IPv4 and one in IPv6. It may be the one of a VPN |

`LastOperation`, on the index page, contains the last executed command, its start time and its status (`running`, `success` or `failure`). The reason of a failure is only available in the logs.

`LastOperation` and each `Pending` command also have an `Origin`, telling what triggered them :

- `udp` : a network packet
- `http` : a REST request
- `companion` : a REST request sent by sleep-on-lan-companion (recognized by its `User-Agent` header, `sleep-on-lan-companion` : this is only an information, which any client can imitate)
- `homeassistant` : a REST request sent by the [Home Assistant integration](#home-assistant) (recognized in the same way, with `sleep-on-lan-homeassistant`)

The logs also contain the IP address of the sender, including for the triggers that were ignored.

`/wol/<mac>` returns `true` once the magic packet is sent (which does not prove that the remote host woke up), and `false` if the MAC address is invalid or if the packet could not be sent : the reason is then in the logs. The HTTP status is `200` in both cases.

`/state/ip/:ip` pings the remote host and returns one of these states :

- `online` : the host answered
- `offline` : the ping was sent, but the host did not answer
- `unknown` : the ping could not be sent (missing rights, host name not resolved, no network route...) or was interrupted because the daemon is stopping, the reason is in the logs. See [Port & rights on processes](#port--rights-on-processes) for the needed rights

![Example of HTTP endpoint](sleep-on-lan-http.png)

You can then easily send any computer running Sleep-On-LAN with an HTTP request, with CURL or anything else : `curl http://192.168.8.4:8009/sleep`, for example.

All other registered custom commands (per configuration) can be triggered in the same way.

## Configuration

An optional configuration file may be used. See [configuration examples](resources/configuration/default/). Order of priority for configuration filenames are : 

1. The filename manually configured inside the command line with the `--config` parameter. If this file is not available on disk, an error is logged and the daemon does not start (exit code `2`) : the other locations are not tried
2. (linux and macOS only) A filename under `/etc/sol.json` (if available on disk)
3. (linux and macOS only) A filename under `/etc/sleep-on-lan.json` (if available on disk)
4. A filename alongside the `sol` binary (i.e., in the same folder) and named `sol.json` (if available on disk). If `sol` is started through a symbolic link, the folder of the link is searched first, then the one of the binary (only the latter if the link is found through the `PATH`)
5. Otherwise, default values will be taken in account

Content of configuration is as follow (everything is optional / below is the whole structure) :

<pre>{
  "Id" : "",
  "Listeners" : ["UDP:9", "HTTP:8009" ],
  "Auth" : {
      "Login" : "myusername",
      "Password" : "mypassword",
      "Key" : "MYSECRETKEY"
  },
  "Discovery" : {
      "Active" : false
  },
  "ExitIfAnyPortIsAlreadyUsed" : false,
  "AvoidDualUDPSending" : {
          "Active": true,
          "Delay": "100ms"
  },
  "DelayBeforeCommands" : {
          "Active": true,
          "Delay": "500ms"
  },
  "LogLevel" : "INFO",
  "HTTPOutput" : "XML",
  "TLS" : {
      "CertFile" : "",
      "KeyFile" : ""
  },
  "BroadcastIP" : "255.255.255.255",
  "Commands" : []
}
</pre>

**Id** is what identifies this host for the clients (sleep-on-lan-companion). If empty (default), it is computed from the identifier of the operating system, which is itself never published : it does not change if the host is renamed or gets another network card, only if the system is reinstalled. It is displayed on the index page and in the logs at startup.

- To choose it, use at most 32 letters, digits, `-` or `_`, not starting with `-` or `_`. An invalid one is replaced by the computed one, and an error is logged at startup.
- It has to be unique on your network. `sol generate-configuration` writes the one of the current host : **empty it, or change it, if you copy the file to another host.** Otherwise, clients can't distinguish them, and could put the wrong one to sleep.
- Cloned systems (virtual machines, disk images) may share the same computed one : in that case, define it.
- Changing it makes this host a new one for the clients.
- It needs version 2.0.0 : older versions refuse to start with a configuration containing it.

**Listeners** defines which mechanism will be activated

- UDP         : will listen on the default port (= 9)
- UDP:&lt;port&gt;  : will listen on the provided port 
- HTTP        : will listen on the default port (= 8009)
- HTTP:&lt;port&gt; : will listen on the provided port
- HTTPS        : will listen on the default port (= 8443), see [HTTPS](#https)
- HTTPS:&lt;port&gt; : will listen on the provided port

Several listeners may be defined (e.g., "UDP:7", "UDP:9", "HTTP:8009")

A listener with an unknown type is ignored, and an invalid port (not between 1 and 65535) is replaced by the default one : in both cases, an error is logged at startup but the daemon still starts.

If no configuration file is provided, UDP:9 and HTTP:8009 are assumed by default.

The REST services are exposed on 0.0.0.0 and are thus accessibles from http://localhost:8009/, http://127.0.0.1:8009/, http://192.168.1.x:8009/ and so on.

Rest service may be secured if needed through an optional `Auth` configuration, with a key, a login and password, or both (any of them is then accepted). It applies to all REST services, but not to UDP packets. Without it, anybody on the network can use these services and see the configured commands.

With a login and a password (`Basic Auth`) : 

<pre>{
  "Listeners" : ["UDP:9", "HTTP:8009" ],
  "Auth" : {
      "Login" : "myusername",
      "Password" : "mypassword"
  }
}
</pre>

Authed REST may still be triggered from a remote host, if needed, through : 

```
curl http://myusername:mypassword@<IP>:<HTTP PORT>/sleep
```

With a key (simpler, and the one to use for sleep-on-lan-companion) :

<pre>{
  "Listeners" : ["UDP:9", "HTTP:8009" ],
  "Auth" : {
      "Key" : "MYSECRETKEY"
  }
}
</pre>

The key is sent in an additional HTTP header, and is never accepted in the URL :

```
curl -H "Authorization: Bearer MYSECRETKEY" http://<IP>:<HTTP PORT>/sleep
```

`sol generate-configuration` generates a random key, mixing upper case, lower case and digits (the key is case-sensitive). HTTP is not encrypted : credentials may be read by somebody able to capture the network traffic, so only use this on a trusted network, or use [HTTPS](#https).

Default output from REST command is `XML` but may be switched from a configuration point of view (by adding a `HTTPOutput : 'JSON'`) or on a per-request basis, by adding either a `?format=JSON` to the request or an `Accept: application/json` header (`?format=` wins if both are there). With `HTTPOutput : 'JSON'`, results are always in JSON. Any other value than `XML` or `JSON` is replaced by `XML` : an error is logged at startup but the daemon still starts. JSON results are sent with the `application/json` content type, XML ones with `text/xml`.

**LogLevel** defines the log level to use. Available values are NONE|OFF, DEBUG, INFO, WARN|WARNING, ERROR, in upper or lower case (versions older than 2.0.0 only accept upper case) ; the daemon does not start with any other value. Logs are just written to the stderr output. An error that prevents the daemon from starting, or that stops it, is always written, even with `OFF`.

**BroadcastIP** defines the broadcast IP used by the /wol service. By default (or if empty), the packet is sent to the broadcast address of each local network.

**TLS** defines the certificate of the `HTTPS` listeners, see [HTTPS](#https). By default (or if empty), one is created, signed by the own authority of the daemon.

**Discovery** if `Active` is `true`, the daemon is announced on the local network through mDNS / DNS-SD, under the `_sleep-on-lan._tcp` service, which allows sleep-on-lan-companion to find it automatically. Not active by default. A HTTP listener is needed. The addresses of docker, virtual machines and interfaces without link are not announced, unless there is no other one ; the announced ones are in the logs.

- Everybody on the network can read what is announced : identifier and name of the host, type of system (`linux`, `windows` or `darwin`), name of this system (`Arch Linux`, `Windows 11 Pro`...), version of the daemon, HTTP port, and type of authentication (never the commands, nor the credentials).
- The announced port is always the HTTP one : a daemon with only an `HTTPS` listener is not announced. If there is also an `HTTPS` listener, and if it could be started, its port (`https`) is added, and the SHA-256 fingerprint of its self-signed authority (`certsha256`) if you don't use your own certificate.
- UDP port `5353` has to be allowed by the firewall.
- Only computers of the same local network see it : it usually does not go through routers, VLANs or VPNs.
- To check it under linux : `avahi-browse -rt _sleep-on-lan._tcp`

**ExitIfAnyPortIsAlreadyUsed** if `true`, the daemon will stop if any port can't be started, whereas if `false` (which is the default), it will continue to start (you may be willing the daemon to be running even if one listener is not startable). When stopped for that reason, the exit code is `1` (whereas it is `0` after `/quit`, `Ctrl+C` or a `SIGTERM`).

**AvoidDualUDPSending** to activate one internal mechanism allowing a small delay before executing commands. This may allow dual UDP sent by some clients to be discarded, instead of being executed twice. False by default. Delay (if feature is enabled) is 100ms by default (can be overriden to something like "1s", ...)

<pre>
{
  "LogLevel" : "INFO",
  "AvoidDualUDPSending" : {
          "Active": true,
          "Delay": "100ms"
  }
}
</pre>

**DelayBeforeCommands** adds a small delay before executing the commands triggered through HTTP or HTTPS, so that the response can be sent before the computer sleeps. Contrary to `AvoidDualUDPSending`, it is active by default, with a delay of 500ms, and does not apply to UDP packets. It is also the minimum delay of the requests using `?delay=`. To disable it :

<pre>
{
  "DelayBeforeCommands" : {
          "Active": false
  }
}
</pre>

For both `AvoidDualUDPSending` and `DelayBeforeCommands`, an invalid delay (including an empty or negative one) is replaced by the default one : an error is logged at startup but the daemon still starts. Use `0s` for no delay.

Even when `AvoidDualUDPSending` is not active, a command is never executed twice at the same time : while it is waiting for its delay or still running, any other request for the same command (through UDP or HTTP) is ignored (except if it is waiting for a requested `?delay=`, which is then replaced). Through HTTP, the result is then `false` instead of `true`.

**Commands** defines the available commands.

By default, a sleep command is defined on all platforms (through `systemctl suspend` on linux, `pmset sleepnow` on macOS and a DLL API call on windows). On windows, `hibernate` and `shutdown` commands are also defined.

You may customize / override this behavior, or add new commands (that will then be available under `http://<IP>:<HTTP PORT>/<operation>` if a HTTP listener is defined), if needed.

Each command has these attributes :
- "Operation" : the name of the operation (for the HTTP url). Has to be unique, and different from the built-in routes (`quit`, `state/local`, `state/local/online`) : otherwise an error is logged at startup, and the command is not available through HTTP (if several commands share the same name, only the first one is). A command named `cancel`, `noop` or `certificate` is available, but replaces the corresponding built-in route. An error is also logged if the name is empty, contains `:` or `*` (these are wildcards : other URLs may then execute the command), or starts or ends with `/`
- "Type" : the type of the operation, either "external" (by default, runs a program directly), "shell" (same, but through a shell : see below) or "internal-dll" (on windows, to trigger a sleep  through a DLL API call)
- "Default" : true or false. Default command will be executed when UDP magic packets are received. If only one command is defined, it will automatically be the default one. With several commands, exactly one should be the default : otherwise an error is logged at startup, and UDP packets trigger the first default one (or nothing if there is none)
- "Command" : for external and shell commands, the exact command that has to be executed (see examples below). If it is empty, a "shell" operation prevents the daemon from starting, and an "external" one puts the computer to sleep, whatever its name is : an error is then logged at startup. May have to contain full path on windows. Never put a password or a token in it : the whole command line is displayed on the index page (readable by anybody on the network without `Auth`) and written in the logs. Store it in a file only readable by the user running the daemon, and have the command be a script that reads this file. A script may leave a program running in the background, but should redirect its output (`my-program > /dev/null 2>&1 &`) : it is no longer read 2 seconds after the end of the script, which may stop this program
- "Sensitive" : true or false (by default). Clients like sleep-on-lan-companion ask for a confirmation before triggering a sensitive command. This is only an information for them : the daemon itself never asks for anything, and a direct HTTP request or a UDP packet still executes the command immediately. On windows, the `shutdown` command defined by default is sensitive
- "Comment" : an optional description of the command, displayed by clients like sleep-on-lan-companion

An "external" command is only split on spaces : quotes, `&&`, `|`, `>`, variables and paths containing spaces do not work (`echo a && echo b` just displays `a && echo b`). Use the type "shell" for these. The command is then interpreted by `/bin/sh` on linux and macOS (not `bash`), and by `cmd.exe` on windows, with the rights of the user running the daemon. It needs version 2.0.0 : older versions refuse to start with a configuration containing it.

"Sensitive" and "Comment" are available on the index page, and need version 2.0.0 : older versions refuse to start with a configuration containing them.

Example 1 : only one (default) operation that will shutdown the system on windows. Through HTTP, the operation will be triggerable with `http://<IP>:<HTTP PORT>/halt`.

<pre>
  "Commands" : [ 
    {
        "Operation" : "halt",
        "Command" : "C:\\Windows\\System32\\Shutdown.exe -s -t 0"
    }]
</pre>

Example 2 : force sleep on windows through the rundll32.exe trick (and not through the default API call)

<pre>
  "Commands" : [ 
    {
        "Operation" : "sleep",
        "Command" : "C:\\Windows\\System32\\rundll32.exe powrprof.dll,SetSuspendState 0,1,1"
    }]
</pre>

Example 3 : default operation will put the computer to sleep on linux and a second operation will be published to shutdown the computer through HTTP.

<pre>
  "Commands" : [ 
    {
        "Operation" : "halt",
        "Command" : "systemctl poweroff",
        "Default" : false,
        "Sensitive" : true,
        "Comment" : "Stops the computer, which has then to be started by hand"
    },
    {
        "Operation" : "sleep",
        "Command" : "systemctl suspend",
        "Default" : true
    }]
</pre>

Example 4 : several commands in a single operation, with a shell on linux. In JSON, each `"` inside the command has to be written `\"`, and each `\` has to be written `\\`.

<pre>
  "Commands" : [ 
    {
        "Operation" : "sleep",
        "Type" : "shell",
        "Command" : "echo \"Suspended on $(date)\" >> /var/log/sol-sleep.log; systemctl suspend"
    }]
</pre>

Example 5 : program whose path contains spaces, on windows.

<pre>
  "Commands" : [ 
    {
        "Operation" : "backup",
        "Type" : "shell",
        "Command" : "\"C:\\Program Files\\My Backup\\backup.exe\" /quiet"
    }]
</pre>

### HTTPS

The REST services are also available through HTTPS once an `HTTPS` listener is added (version 2.0.0 or later is needed) :

<pre>{
  "Listeners" : ["UDP:9", "HTTP:8009", "HTTPS:8443" ]
}
</pre>

The HTTP listener remains available : remove it from `Listeners` to only accept HTTPS (the daemon is then no longer announced by `Discovery`). HTTPS encrypts the requests, but does not restrict who can send them : this is still up to `Auth`.

#### With a self-signed certificate (default)

Nothing else is needed. The daemon has its own authority, which signs the certificate of the `HTTPS` listeners :

- **The authority** is the only thing that clients have to know. It is valid for 10 years, and created at the first start in `sol-tls.pem`, in the folder of the configuration file (or of the binary if there is none). If this folder can't be written, a warning is logged and another authority is created at each start.
- **The certificate** is valid for one year, only kept in memory, and created again at each start or before it expires. Clients have nothing to do when it changes.

As this authority is not a known one, browsers display a warning, and other clients have to ignore it or to be given the authority :

```
curl -k https://<IP>:8443/noop
curl -o sol.crt http://<IP>:8009/certificate
curl --cacert sol.crt https://<IP>:8443/noop
```

- With `-k`, the traffic is encrypted but the identity of the host is not verified.
- **Never copy `sol-tls.pem` itself**, neither to clients nor to another host : it also contains the private key, that `/certificate` never returns.
- The authority and the certificate are valid for `<hostname>`, `<hostname>.local`, `sol-<id>.local`, `localhost`, and the IP addresses that the host had on the local network when the authority was created (without the ones of docker or virtual machines). They are in the logs at that time.
- If an IP address changes, they remain valid for the previous ones only : use the name of the host, or create a new authority, to be installed again on the clients.
- The SHA-256 fingerprint of the authority is in the logs at each start.
- To create a new authority, delete `sol-tls.pem` and restart the daemon.
- On windows, `sol-tls.pem` has the rights of its folder : check that other users can't read it.

#### Install the authority on a client

`/certificate` returns the authority in PEM format, over HTTP or HTTPS and without authentication (or a `404` if you use your own certificate). The certificate signed by it is not included, as it must not be installed : clients receive it at each connection. For example :

```bash
# Download. Without any HTTP listener : curl -k -o sol.crt https://<IP>:8443/certificate
curl -f -o sol.crt http://<IP>:8009/certificate
# Must be the fingerprint displayed in the logs of the daemon
openssl x509 -in sol.crt -noout -fingerprint -sha256

# Debian, Ubuntu
sudo cp sol.crt /usr/local/share/ca-certificates/sol.crt && sudo update-ca-certificates
# Arch Linux, Fedora
sudo trust anchor sol.crt
# macOS
sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain sol.crt
# Windows (as administrator)
certutil -addstore Root sol.crt
```

- **Compare the fingerprint before installing the authority** : somebody controlling the network could replace the download by another one. The fingerprint announced by `Discovery` is not a proof either, as it comes from the same network.
- A program should download the authority only once, keep it, and then refuse any other one for this host, rather than downloading it again. It must not remember the fingerprint of the certificate itself, which changes at each start.
- The authority is restricted to the names and addresses of this host : even with its private key, it can't be used to impersonate other sites.
- Restart the browser completely after the installation (`chrome://restart` or `brave://restart`) : it may only read the certificates of the system when it starts.
- Some programs, like Firefox, may use their own list of authorities. If Firefox still displays a warning, import `sol.crt` in its settings : `Privacy & Security`, `View Certificates...`, `Authorities`, then trust it to identify websites.

#### With your own certificate (Let's Encrypt...)

<pre>{
  "Listeners" : ["UDP:9", "HTTPS:8443" ],
  "TLS" : {
      "CertFile" : "/etc/letsencrypt/live/sol.example.com/fullchain.pem",
      "KeyFile" : "/etc/letsencrypt/live/sol.example.com/privkey.pem"
  }
}
</pre>

Both files are in PEM format, and have to be readable by the user running the daemon (by default, only `root` can read the ones of certbot). Relative paths start from the folder of the configuration file. Renewed files are used automatically, without any restart. If they can't be read at startup, an error is logged and HTTPS is not available : the self-signed authority is never used instead.

The daemon does not request certificates by itself : use a tool like [certbot](https://certbot.eff.org/), [acme.sh](https://github.com/acmesh-official/acme.sh) or [lego](https://github.com/go-acme/lego). Let's Encrypt needs a domain name that you own, and does not issue certificates for local addresses (`192.168.x.x`, `.local`). With its `DNS-01` validation, the host does not have to be reachable from the Internet, which is strongly advised for this program. For a local network without any domain, [mkcert](https://github.com/FiloSottile/mkcert) creates certificates accepted by the computers on which its authority is installed.

## Installation

### Under windows

The Sleep-On-Lan process may be run manually or, for convenience, started automatically in the background, either with the built-in Task Scheduler or as a service through NSSM.

#### Under old windows versions

`go`, the language used by this project, no longer supports the versions older than Windows 10 and Windows Server 2016. For them, use the `sol-windows7-*` archives : same program, same features, but built with [go-legacy-win7](https://github.com/thongtech/go-legacy-win7), an unofficial version of `go`. On Windows 10 or later, prefer the regular archives.

This is experimental, as it has not been tested on these systems yet : please report in the [issues](https://github.com/SR-G/sleep-on-lan/issues) whether it works for you, with your exact version of Windows.

On Windows 7 and Windows Server 2008 R2, the PowerShell commands of the next section do not exist : use [NSSM](#with-nssm) instead.

Alternatively, you can still use older versions (like 1.1.1) on Windows 7. It will still be compatible with [sleep-on-lan-companion](http://github.com/SR-G/sleep-on-lan-companion) (but with a few less features, like no HTTPS, etc.) and not with the [home-assistant integration](http://github.com/SR-G/sleep-on-lan-homeassistant) (which require mDNS discovery added with 2.0.0).

#### With the Task Scheduler (no extra tool)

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

#### With NSSM

The Sleep-On-Lan process may also be installed as a service with [NSSM](https://nssm.cc/) (the Non-Sucking Service Manager). To be executed as admin (Right click on the .cmd file that you created > Execute as administrator).

Usage :

<pre>nssm install &lt;service name&gt; &lt;full path to binary&gt;
</pre>

Installation example :

<pre>c:\Tools\nssm\2.24\win64\nssm.exe install SleepOnLan c:\Tools\Sleep-On-Lan\sol.exe
</pre>

Removal example : 

<pre>c:\Tools\nssm\2.24\win64\nssm.exe remove SleepOnLan confirm
</pre>

Configure logs of the service in an external file (adjust the paths as needed) : 

<pre>C:\Tools\nssm\2.24\win64\nssm.exe set SleepOnLan AppStdout "C:\Tools\SleepOnLan\sleeponlan-windows.log"
C:\Tools\nssm\2.24\win64\nssm.exe set SleepOnLan AppStderr "C:\Tools\SleepOnLan\sleeponlan-windows.log"
</pre>

The daemon releases its console a few moments after its start, so that no `conhost.exe` process remains. NSSM can then no longer stop it with Ctrl+C : stopping the service may take a few seconds, and ends the process abruptly.

These commands are also available as [scripts](resources/script/windows/) (`.bat` files, included in the archive, paths have to be adjusted).

Reference : [nssm](https://nssm.cc/usage)

### Under Linux

#### Port & rights on processes

The Sleep-On-Lan process must use (usually) port 9 (see configuration section if you need another port or if you need to listen to several UDP ports).

Thus the process has either to be ran as `root`, either has to have the authorization to start on ports &lt; 1024.

The following example allows the process to run on ports &lt; 1024 on recent Linux kernels (for example on ubuntu) :

<pre>sudo setcap 'cap_net_bind_service=+ep' /path/to/sol_binary
nohup /path/to/sol_binary &gt; /var/log/sleep-on-lan.log 2&gt;&1 &
</pre>

So to summarize : if you are facing the error inside logs `listen udp :9: bind: permission denied`, you either need to run the program as root, either to apply the proper setcap permission.

On Linux, the `/state/ip/:ip` endpoint also needs the right to send pings, otherwise it always returns `unknown`. When not running as `root`, grant both permissions at once (each `setcap` call replaces the previous one) :

<pre>sudo setcap 'cap_net_bind_service,cap_net_raw=+ep' /path/to/sol_binary
</pre>

#### Daemonization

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

### Under macOS

macOS support is **experimental** : please report on [issue #78](https://github.com/SR-G/sleep-on-lan/issues/78) whether it works for you.

#### Download or build

Download the archive matching your Mac (see [Usage](#usage)) and extract it, or build the binary. With [go](https://go.dev/dl/) installed (go 1.26 requires macOS 12 or later, go 1.27 requires macOS 13 or later), from a clone of this repository :

```bash
cd src
go build -o sol .
```

To build from another system, add `GOOS=darwin` and either `GOARCH=arm64` (Apple Silicon) or `GOARCH=amd64` (Intel) before `go build`. A binary downloaded from the internet may be blocked by macOS until you run `xattr -d com.apple.quarantine sol`.

#### Start automatically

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

#### Troubleshooting

- The MAC address to reverse is the one displayed in the logs at start. On Wi-Fi, it may change if "Private Wi-Fi Address" is enabled for the network.
- If the macOS firewall is enabled, incoming connections have to be allowed for `sol`.

## Miscellaneous

### Available commands

Just launch `sol help` (or `sol --help`) : 

<!-- weavehelp:start -->
```shell
sleep-on-lan
Daemon allowing to send a linux, windows or macOS computer to sleep

USAGE:
    sleep-on-lan [OPTIONS] [COMMAND]

ARGS:
    [COMMAND]  Optional command (generate-configuration : generate a default configuration JSON file) [values: generate-configuration]

OPTIONS:
    -c, --config <FILE>  Configuration file to use (optional, default is 'sol.json' next to the binary)
    -v, --verbose        Force DEBUG log level (will override what may be defined in JSON configuration)
    -h, --help           Print help information
    -V, --version        Print version information
```
<!-- weavehelp:end -->

Summary of the options :

<!-- weavedoc:start -->
| Long | Short | Description |
| --- | --- | --- |
| `--config` | `-c` | Configuration file to use (optional, default is 'sol.json' next to the binary) |
| `--verbose` | `-v` | Force DEBUG log level (will override what may be defined in JSON configuration) |
| `<COMMAND>` | - | Optional command (generate-configuration : generate a default configuration JSON file) |
<!-- weavedoc:end -->

### Generate a default configuration

Just launch either `sol generate-configuration` (console output) or `sol --config sol-default.json generate-configuration` to generate a valid default configuration (the same ones than what is applied if no external configuration is applied, except for the randomly generated `Key` : HTTP requests then need it, remove it if you do not want any authentication). It also contains the current `Id` of the host, to be emptied before copying the file to another one. An existing file is never replaced : an error is then logged, and the exit code is `1`. When written on disk, the file is only readable by its owner, because of this key : the daemon has to be allowed to read it. The console output may also be redirected (`sol generate-configuration > sol.json`), but prefer `--config` : a redirected file has the usual rights, thus often readable by other users, and Windows PowerShell 5.1 writes it in UTF-16, which the daemon can't read. Remember that to use that file (once generated and updated), you have either to name it exactly like the binary name + JSON extension (probably `sol.json`), or to specify a specific path with the `--config` command line configuration parameter.

```
{
    "Id": "0b8dc7a21f3e",
    "Listeners": [
        "UDP:9",
        "HTTP:8009"
    ],
    "LogLevel": "INFO",
    "BroadcastIP": "",
    "ExitIfAnyPortIsAlreadyUsed": false,
    "Commands": [
        {
            "Operation": "sleep",
            "Command": "systemctl suspend",
            "Default": true,
            "Type": "external",
            "Sensitive": false,
            "Comment": ""
        }
    ],
    "Auth": {
        "Login": "",
        "Password": "",
        "Key": "Q7M2XK4TB6ZPA3WD"
    },
    "HTTPOutput": "XML",
    "AvoidDualUDPSending": {
        "Active": false,
        "Delay": "100ms"
    },
    "DelayBeforeCommands": {
        "Active": true,
        "Delay": "500ms"
    },
    "Discovery": {
        "Active": false
    },
    "TLS": {
        "CertFile": "",
        "KeyFile": ""
    }
}
```

### Troubleshooting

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

### Logs

Expected logs when starting the process should be : 

![Example of start logs](sleep-on-lan-start-logs.png)

### Standalone sleep on lan under windows

Another way to sleep a windows computer remotely :

<pre>net rpc SHUTDOWN -f -I xxx.xxx.xxx.xxx -U uname%psswd
</pre>

### Other similar projects

- [Sleep On Lan](https://github.com/philipnrmn/sleeponlan) (pure java implementation, magic anti-packet starts with 6 * 0x00 instead of 6 * 0xFF)

### Home Assistant

A dedicated integration, [sleep-on-lan-homeassistant](https://github.com/SR-G/sleep-on-lan-homeassistant), displays the computers running Sleep-On-LAN in Home Assistant, wakes them up and triggers their commands. It needs version 2.0.0 of the daemon, with a HTTP listener.

With `"Discovery" : { "Active" : true }` in the configuration of the daemon, Home Assistant finds it automatically. Otherwise, add it with its IP address and its HTTP port. No MQTT broker is needed.

### OpenHab v2 configuration

Example of configuration under OpenHab (2.x).

![OpenHab](sleep-on-lan-openhab.png)

This is a very standard configuration : MAC addresses have just to be reversed.

<pre>
Switch  Network_WoL_Solaris   	"Wake PC (solaris)"   <wake>		(WoL, Status, Network)   { wol="192.168.8.255#14:da:e9:01:98:19" }
Switch  Network_WoL_Jupiter   	"Wake PC (jupiter)"   <wake>		(WoL, Status, Network)   { wol="192.168.8.255#bc:5f:f4:2b:df:26" }
Switch  Network_WoL_Laptop   	"Wake PC (laptop)"    <wake>		(WoL, Status, Network)   { wol="192.168.8.255#C4:D9:87:7A:78:35" }

Switch  Network_SoL_Solaris   	"Sleep PC (solaris)"  <sleep>		(WoL, Status, Network)   { wol="192.168.8.255#19:98:01:e9:da:14" }
Switch  Network_SoL_Laptop   	"Sleep PC (laptop)"   <sleep>		(WoL, Status, Network)   { wol="192.168.8.255#35:78:7A:87:D9:C4" }
</pre>

## Development

### Regular operations

A few commands are available through the provided `Makefile` (`make help` lists all of them). They need `go`, either installed locally or from the container below.

- Create the binary for the current platform, under `bin/` :

```bash
make build
```

- Create binaries for all platforms, under `bin/<os>_<arch>/` :

```bash
make install
```

- Create distribution (one file per platform, under `distribution/` : binaries for linux, archives for windows and macOS - note, `zip` package is required). The first time, this downloads the patched `go` used for Windows 7 in `.cache/`, which only works from linux/amd64 :

```bash
make distribution
```

- Update the command line options in this file (between the `weavehelp` and `weavedoc` markers, never to be edited by hand), after a change in `src/command_line.go` :

```bash
make doc
```

- Clean everything : 

```bash
make clean
```

- Build and launch the binary with the development configuration (HTTP on port 9009 ; calling `/sleep` really suspends the computer) : 

```bash
make run
```

### Release procedure

- Update release version in makefile (`VERSION` and `VERSION_LABEL`, the only place where it is defined)
- Check whether [go-legacy-win7](https://github.com/thongtech/go-legacy-win7/releases), used for Windows 7, has a newer version (security fixes) : if so, update both `LEGACY_GO_VERSION` and `LEGACY_GO_SHA256` (`linux_amd64.tar.gz` file) in the makefile
- Complete the section of this version in [CHANGELOG.md](CHANGELOG.md) (`## 2.0.0`, shared by `SNAPSHOT` and `RELEASE`)
- Commit everything & create new tag

```bash
VERSION="2.0.0-RELEASE"
git switch master
git pull --ff-only origin master
git tag -a v${VERSION} -m "Release v${VERSION}"
git push origin v${VERSION}
```
- Build from a clean checkout : `--version` displays the git commit and its date (not the compilation date), and flags uncommitted changes. Binaries built without the makefile report `dev` as version
- Pushing the tag starts the `Release` GitHub workflow : it runs the checks, then `make distribution`, and publishes all the files on GitHub with their `checksums.txt`. The tag must be the version displayed by `make get-version`, otherwise the workflow fails. The release description contains the section of `CHANGELOG.md` (mandatory), the commits since the last `RELEASE`, and the merged pull requests. `SNAPSHOT` versions are published as pre-releases
- Change Makefile (increase number, switch back to SNAPSHOT)


### TODO

- [x] Upgrade dependencies
  - [x] Regular dependencies
  - [x] Echo v4 to Echo v5
    - [x] Allow endpoints with or without trailing slashes
- [x] Replace flaggy with [argweave](https://github.com/SR-G/argweave)
- [x] Expose endpoints for sleep-on-lan-companion
- [ ] Implement IPv6
- [ ] Fully replace colored logging witgh slog features, maybe [tint](https://github.com/lmittmann/tint)
