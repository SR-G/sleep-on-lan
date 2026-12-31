#!/usr/bin/env bash
# Checks a sol binary end to end WITHOUT sleeping the machine : commands only create marker files.
# Usage : smoke-test.sh <sol binary>   (default ports 9/UDP, 8009/TCP and 8443/TCP must be free and bindable)
set -euo pipefail

SOL=$1
WORK=$(mktemp -d)
PID=""
cleanup() {
	status=$?
	if [ -n "$PID" ]; then kill "$PID" 2>/dev/null || true; fi
	if [ -f "$WORK/background.pids" ]; then xargs kill < "$WORK/background.pids" 2>/dev/null || true; fi
	if [ "$status" -ne 0 ]; then echo "FAILED, daemon logs :"; cat "$WORK/run.log" 2>/dev/null || true; fi
	rm -rf "$WORK"
}
trap cleanup EXIT

wait_for() { # <description> <command...>
	local description=$1
	shift
	for _ in $(seq 1 50); do
		if "$@" >/dev/null 2>&1; then echo "OK : $description"; return 0; fi
		sleep 0.2
	done
	echo "KO : $description"
	return 1
}

"$SOL" generate-configuration > "$WORK/default.json"
python3 -m json.tool "$WORK/default.json" > /dev/null
echo "OK : generated configuration is valid once redirected"

if [ "$(uname)" = "Darwin" ]; then
	test -x /usr/bin/pmset
	grep -q '"/usr/bin/pmset sleepnow"' "$WORK/default.json"
	echo "OK : default macOS command"
fi

# Its background process keeps the output open, which must not prevent the command from being triggered again
cat > "$WORK/background.sh" <<SCRIPT
#!/bin/sh
sleep 60 &
echo \$! >> "$WORK/background.pids"
SCRIPT
chmod +x "$WORK/background.sh"
triggered_again() { curl -sf 'http://127.0.0.1:8009/background?format=JSON' | grep -q '"Result": true'; }

# Listeners have no port on purpose : default ones have to be used
cat > "$WORK/sol.json" <<JSON
{
  "Listeners": ["UDP", "HTTP", "HTTPS"],
  "ExitIfAnyPortIsAlreadyUsed": true,
  "Commands": [
    {"Operation": "from-udp", "Command": "/usr/bin/touch $WORK/udp", "Default": true, "Type": "external"},
    {"Operation": "from-http", "Command": "/usr/bin/touch $WORK/http", "Default": false, "Type": "external"},
    {"Operation": "background", "Command": "$WORK/background.sh", "Default": false, "Type": "external"},
    {"Operation": "shell", "Command": "FILE='with space' && echo ok | cat > \\"$WORK/\$FILE\\"", "Default": false, "Type": "shell"}
  ]
}
JSON
"$SOL" -c "$WORK/sol.json" > "$WORK/run.log" 2>&1 &
PID=$!

wait_for "HTTP listener on default port" curl -sf http://127.0.0.1:8009/state/local/online
wait_for "HTTPS listener on default port" curl -skf https://127.0.0.1:8443/state/local/online
test -s "$WORK/sol-tls.pem"
curl -sf -o "$WORK/sol.crt" http://127.0.0.1:8009/certificate
(! grep -q "PRIVATE KEY" "$WORK/sol.crt")
curl -sf --cacert "$WORK/sol.crt" https://127.0.0.1:8443/state/local/online > /dev/null
echo "OK : HTTPS verified with the downloaded authority"
# Firefox refuses an authority as the certificate of a site
openssl s_client -connect 127.0.0.1:8443 < /dev/null 2>/dev/null | openssl x509 -noout -text > "$WORK/issued.txt"
grep -q "CA:FALSE" "$WORK/issued.txt"
echo "OK : the certificate is not the authority itself"
wait_for "UDP listener on default port" grep -F 'UDP packets on port [9]' "$WORK/run.log"

curl -sf http://127.0.0.1:8009/from-http > /dev/null
wait_for "command executed through HTTP" test -f "$WORK/http"
test ! -f "$WORK/udp"

curl -sf http://127.0.0.1:8009/shell > /dev/null
wait_for "command interpreted by a shell" grep -x ok "$WORK/with space"

triggered_again
wait_for "command leaving a background process" test -s "$WORK/background.pids"
wait_for "same command triggered again" triggered_again

curl -sf 'http://127.0.0.1:8009/?format=JSON' > "$WORK/index.json"
python3 - "$WORK/index.json" <<'PY'
import json, socket, sys
hosts = json.load(open(sys.argv[1]))["Hosts"]["Hosts"]
mac = next(h["MacAddress"] for h in hosts if len(h["MacAddress"]) == 17 and h["MacAddress"] != "00:00:00:00:00:00")
packet = b"\xff" * 6 + bytes.fromhex(mac.replace(":", ""))[::-1] * 16
socket.socket(socket.AF_INET, socket.SOCK_DGRAM).sendto(packet, ("127.0.0.1", 9))
PY
wait_for "command executed through UDP" test -f "$WORK/udp"

curl -sf http://127.0.0.1:8009/quit > /dev/null
wait "$PID"
PID=""
echo "OK : daemon stopped"
