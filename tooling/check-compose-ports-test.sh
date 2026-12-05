#!/bin/sh
# Holds what tooling/check-compose-ports.sh accepts and refuses.
#
# Usage: tooling/check-compose-ports-test.sh, from the repository root.

set -eu

cases=0

# expect <pass|fail> <the lines under a service>
expect() {
	if printf 'services:\n  a:\n%b\n' "$2" \
		| tooling/check-compose-ports.sh /dev/stdin >/dev/null; then got=pass; else got=fail; fi
	test "$got" = "$1" \
		|| { echo "check-compose-ports-test: want $1, got $got for: $2" >&2; exit 1; }
	cases=$((cases + 1))
}

expect pass '    ports:\n      - "127.0.0.1:5432:5432"'
expect pass '    ports:\n      - "127.0.0.1:${PORT:-5432}:5432"\n      - "127.0.0.1::8080"'
expect pass '    ports: !override\n    # why\n    - "127.0.0.1::8080"\n    image: x'
expect pass '    ports: !reset []'
expect fail '    ports:\n      - "5432:5432"'
expect fail '    ports:\n      - "${PORT:-5432}:5432"'
expect fail '    ports:\n      - "0.0.0.0:5432:5432"'
expect fail '    ports:\n      - "127.0.0.1:1:1"\n      # why\n\n      - 8080'
expect fail '    ports: !override\n    - "8080:8080"'
expect fail '    ports: ["8080:8080"]'
expect fail '    ports:\n      - target: 80\n        published: 8080'

echo "check-compose-ports-test: $cases cases"
