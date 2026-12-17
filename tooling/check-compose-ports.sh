#!/bin/sh
# check-compose-ports fails on a compose file publishing a port anywhere
# but 127.0.0.1. Docker publishes a bare port on every interface, and
# its iptables rules bypass the host's firewall, so such a port is open
# to the LAN and the VPN.
#
# It reads text rather than a parsed document, so it accepts only the
# one form this repository writes: a block list of
# "127.0.0.1:<host>:<container>" strings, or an empty list. The long
# syntax and an inline list fail, whatever address they name.
#
# Usage: tooling/check-compose-ports.sh <compose file>...

set -eu

test $# -gt 0 \
	|| { echo 'check-compose-ports: no compose file to read — the file sweep is broken' >&2; exit 1; }
echo "check-compose-ports: $# compose files"

awk '
function bad() { printf "%s:%d: not published on 127.0.0.1: %s\n", FILENAME, FNR, $0; failed = 1 }
FNR == 1 { inside = 0 }
/^[[:space:]]*(#|$)/ { next }
{ indent = match($0, /[^ ]/) - 1 }
inside && (indent > depth || (indent == depth && /^ *-/)) {
	if (/^ *- "127\.0\.0\.1:[^"]*"[[:space:]]*(#.*)?$/) published++
	else bad()
	next
}
{ inside = 0 }
/^ *(- )?ports:/ {
	value = $0
	sub(/^ *(- )?ports:[[:space:]]*/, "", value)
	sub(/[[:space:]]*#.*/, "", value)
	if (value == "" || value == "!override") { inside = 1; depth = indent }
	else if (value != "[]" && value != "!reset []") bad()
}
END {
	if (failed) exit 1
	printf "check-compose-ports: %d published ports, every one on 127.0.0.1\n", published
}
' "$@"
