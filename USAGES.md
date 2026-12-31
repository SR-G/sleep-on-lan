# Usages

Examples of how to put computers to sleep (and wake them up) from other devices and programs. The daemon has to be [installed](INSTALL.md) on each computer to put to sleep.

- [Usages](#usages)
  - [Principle](#principle)
  - [Home automation](#home-automation)
    - [Home Assistant](#home-assistant)
    - [openHAB](#openhab)
  - [Desktop : sleep-on-lan-companion](#desktop--sleep-on-lan-companion)
  - [Other tools](#other-tools)
    - [wakeonlan](#wakeonlan)
    - [curl](#curl)
    - [PowerShell](#powershell)
    - [Scheduled sleep with cron](#scheduled-sleep-with-cron)
    - [Without Sleep-On-LAN, for windows](#without-sleep-on-lan-for-windows)

## Principle

Two ways are available, which may be used together :

| | Magic packet (UDP) | HTTP or HTTPS |
| --- | --- | --- |
| Usable with | Any Wake-on-LAN tool | Anything able to send an HTTP request |
| What to give | The MAC address, written in reverse order (`c4:d9:87:7a:78:35` becomes `35:78:7a:87:d9:c4`) | The address of the computer and the operation, e.g. `http://192.168.8.4:8009/sleep` |
| Triggers | The default command only | Any configured command, with an optional delay |
| Authentication | None | Optional |
| Result | None | Whether the command was accepted |

The reversed MAC address is displayed in the logs of the daemon when it starts. All the endpoints are described in the [README](README.md#sleep-through-rest-service).

A computer that is asleep can't answer to HTTP : to wake it up, send the regular magic packet, or ask another computer running Sleep-On-LAN to do so with `/wol/<mac>`.

## Home automation

### Home Assistant

A dedicated integration, [sleep-on-lan-homeassistant](https://github.com/SR-G/sleep-on-lan-homeassistant), displays the computers running Sleep-On-LAN in Home Assistant, wakes them up and triggers their commands. It needs version 2.0.0 of the daemon, with a HTTP/HTTPS listener.

With `"Discovery" : { "Active" : true }` in the configuration of the daemon, Home Assistant finds it automatically. Otherwise, add it with its IP address and its HTTP port. No MQTT broker is needed.

### openHAB

Example of configuration under openHAB (2.x), with its Wake-on-LAN binding.

![OpenHab](sleep-on-lan-openhab.png)

This is a very standard configuration : MAC addresses have just to be reversed.

<pre>
Switch  Network_WoL_Solaris   	"Wake PC (solaris)"   <wake>		(WoL, Status, Network)   { wol="192.168.8.255#14:da:e9:01:98:19" }
Switch  Network_WoL_Jupiter   	"Wake PC (jupiter)"   <wake>		(WoL, Status, Network)   { wol="192.168.8.255#bc:5f:f4:2b:df:26" }
Switch  Network_WoL_Laptop   	"Wake PC (laptop)"    <wake>		(WoL, Status, Network)   { wol="192.168.8.255#C4:D9:87:7A:78:35" }

Switch  Network_SoL_Solaris   	"Sleep PC (solaris)"  <sleep>		(WoL, Status, Network)   { wol="192.168.8.255#19:98:01:e9:da:14" }
Switch  Network_SoL_Laptop   	"Sleep PC (laptop)"   <sleep>		(WoL, Status, Network)   { wol="192.168.8.255#35:78:7A:87:D9:C4" }
</pre>

The commands may also be triggered through HTTP, for example from a rule :

<pre>
rule "Sleep PC (laptop)"
when
    Item Sleep_Laptop received command ON
then
    sendHttpGetRequest("http://192.168.8.4:8009/sleep", 5000)
end
</pre>

## Desktop : sleep-on-lan-companion

[sleep-on-lan-companion](https://github.com/SR-G/sleep-on-lan-companion) is an application for the notification area (linux and windows), that wakes up and puts to sleep all the computers running Sleep-On-LAN. It uses HTTP : an `HTTP` or `HTTPS` listener is needed.

On each computer to manage, these settings are useful (see [Configuration](README.md#configuration)) :

- `Discovery`, to be found automatically on the local network
- `Auth.Key`, to protect the commands with a key
- `Sensitive` and `Comment`, on the commands that need a confirmation or a description

## Other tools

### wakeonlan

Any Wake-on-LAN tool works (command line, Android applications...). For example with the [wakeonlan script](https://github.com/jpoliv/wakeonlan), available as a debian package, where `192.168.8.255` is the broadcast address of the network :

```bash
# Regular MAC address : wakes the computer up
wakeonlan -i 192.168.8.255 c4:d9:87:7a:78:35
# Reversed MAC address : puts the computer to sleep
wakeonlan -i 192.168.8.255 35:78:7a:87:d9:c4
```

### curl

```bash
# Sleep now, or in 30 minutes, then change your mind
curl http://192.168.8.4:8009/sleep
curl "http://192.168.8.4:8009/sleep?delay=30m"
curl http://192.168.8.4:8009/cancel

# With a key
curl -H "Authorization: Bearer MYSECRETKEY" http://192.168.8.4:8009/sleep

# Check that everything works, without executing anything
curl http://192.168.8.4:8009/noop

# Wake another computer up, through this one
curl http://192.168.8.4:8009/wol/c4:d9:87:7a:78:35
```

For HTTPS, see [HTTPS](README.md#https).

### PowerShell

```powershell
Invoke-RestMethod -Uri 'http://192.168.8.4:8009/sleep' -Headers @{ Authorization = 'Bearer MYSECRETKEY' }
```

### Scheduled sleep with cron

From a computer or a server that is always on, for example each day at 23:30 :

```
30 23 * * * curl -s -o /dev/null http://192.168.8.4:8009/sleep
```

### Without Sleep-On-LAN, for windows

A windows computer can also be shut down (not put to sleep) from linux with samba, using a windows account :

<pre>net rpc SHUTDOWN -f -I xxx.xxx.xxx.xxx -U uname%psswd
</pre>

From another windows computer, [PsShutdown](https://learn.microsoft.com/en-us/sysinternals/downloads/psshutdown) (Microsoft Sysinternals) can also put it to sleep (`-d`) or hibernate it (`-h`), using an administrator account of the remote computer (the password is asked) :

<pre>psshutdown64.exe \\xxx.xxx.xxx.xxx -u uname -h -t 0
</pre>

It can also be the command executed by Sleep-On-LAN : see [With PsShutdown](README.md#with-psshutdown).
