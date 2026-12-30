---
name: sol-verify
description: Build and exercise the Sleep-On-LAN daemon safely, without suspending the machine. Use after any change under src/, or when asked to run, test or check sol. Covers static checks for all platforms, the HTTP routes and the UDP trigger.
---

# Verify Sleep-On-LAN safely

The default command suspends the host. Always pass `-c` with a harmless command and high ports. A missing `--config` file stops the daemon with exit code 2, but without `-c` it uses other files, then the defaults.

## 1. Static checks

From `src/`, for every platform that has a `sleeper_<goos>.go`:

```bash
gofmt -l .
go test .
for os in linux windows darwin; do echo "$os"; GOOS=$os go vet . ; done
```

## 2. Smoke test

`.github/scripts/smoke-test.sh <binary>` checks default ports, HTTP, UDP and shutdown with harmless commands. It needs ports 9, 8009 and 8443, so on Linux run it in a private network namespace, from the repository root:

```bash
(cd src && go build -o /tmp/sol .)
unshare -rn bash -c 'ip link set lo up; ip link add d0 type dummy; ip addr add 10.9.9.1/24 dev d0; ip link set d0 up; .github/scripts/smoke-test.sh /tmp/sol'
```

## 3. Run by hand with a harmless command

From `src/`:

```bash
W=$(mktemp -d)
cat > "$W/t.json" <<'JSON'
{"Listeners":["UDP:19009","HTTP:18009"],"BroadcastIP":"127.0.0.1","ExitIfAnyPortIsAlreadyUsed":true,
 "Commands":[{"Operation":"test","Command":"true","Default":true,"Type":"external"}]}
JSON
go build -o "$W/sol" . && test -s "$W/t.json" && { timeout 30 "$W/sol" -c "$W/t.json" > "$W/run.log" 2>&1 & }
sleep 1
curl -si http://127.0.0.1:18009/
curl -si http://127.0.0.1:18009/noop   # built-in, executes nothing
curl -si http://127.0.0.1:18009/test
```

## 4. Trigger over UDP

Replace the MAC with one listed by `GET /` (an interface that has an IP address):

```bash
python3 - aa:bb:cc:dd:ee:ff <<'PY'
import socket, sys
mac = bytes.fromhex(sys.argv[1].replace(":", ""))[::-1]
socket.socket(socket.AF_INET, socket.SOCK_DGRAM).sendto(b"\xff" * 6 + mac * 16, ("127.0.0.1", 19009))
PY
sleep 1
curl -s http://127.0.0.1:18009/quit
cat "$W/run.log"
```

Expect `matches a local address`, then `Command correctly executed`.

## Limits

This does not prove that the host really sleeps, that broadcasts arrive from another machine, or that ports below 1024 can be bound. Say so when reporting. Mask MAC and IP addresses before sharing logs.
