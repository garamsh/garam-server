#!/bin/sh
# bot-boundary-test runs tooling/ci/bot-boundary.sh against a scratch
# repository: a clean tree passes, and each violation form fails, in both
# directions, so a form the script stopped reading shows here
# (ADR-0218). Run from the repository root.

set -eu

root=$(pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT INT TERM

repo=$scratch/repo
mkdir -p "$repo/tooling/ci" "$repo/bot/api" "$repo/bot/internal" "$repo/platform"
cp tooling/ci/bot-boundary.sh "$repo/tooling/ci/"
g() { command git -C "$repo" -c user.name=test -c user.email=test@invalid "$@"; }

M=github.com/garamsh/garam
clean() {
	rm -f "$repo"/bot/internal/*.go "$repo"/platform/*.go
	printf 'module %s/bot\n\nrequire %s/bot/api v0.0.0\n' "$M" "$M" >"$repo/bot/go.mod"
	printf 'module %s/platform\n\nrequire %s/bot/api v0.0.0\n' "$M" "$M" >"$repo/platform/go.mod"
	printf 'package a\n\nimport "%s/bot/api"\n' "$M" >"$repo/bot/internal/a.go"
	printf 'package p\n\nimport (\n\tx "%s/bot/api/agent/v1"\n)\n' "$M" >"$repo/platform/p.go"
}

cases=0
failed=0
# expect <pass|fail> <name>: runs the script over the tree as it stands.
expect() {
	cases=$((cases + 1))
	g add -A
	if (cd "$repo" && tooling/ci/bot-boundary.sh) >"$scratch/out" 2>&1; then got=pass; else got=fail; fi
	[ "$got" = "$1" ] || {
		echo "bot-boundary-test: $2: expected $1, got $got: $(cat "$scratch/out")" >&2
		failed=$((failed + 1))
	}
}

g init -q
clean
expect pass 'a clean tree'

# Direction 1: bot/ reaches into garam outside bot/, in each import form.
for form in 'import "%s/lib/grn"' 'import _ "%s/lib/grn"' 'import g "%s/lib/grn"' 'import . "%s/lib/grn"' 'import (\n\t_ "%s/lib/grn"\n)'; do
	clean
	# shellcheck disable=SC2059
	printf "package a\n\n$form\n" "$M" >"$repo/bot/internal/b.go"
	expect fail "bot/ imports garam outside bot/: $form"
done
clean
printf 'module %s/bot\n\nrequire %s/lib/grn v0.0.0\n' "$M" "$M" >"$repo/bot/go.mod"
expect fail 'bot/go.mod requires garam outside bot/'

# Direction 2: garam reaches into bot/ beyond bot/api.
for form in 'import "%s/bot/internal/x"' 'import _ "%s/bot/operator"' 'import g "%s/bot"' 'import (\n\t_ "%s/bot/operator/pkg"\n)'; do
	clean
	# shellcheck disable=SC2059
	printf "package p\n\n$form\n" "$M" >"$repo/platform/q.go"
	expect fail "garam imports bot/ beyond bot/api: $form"
done
clean
printf 'module %s/platform\n\nrequire %s/bot/operator v0.0.0\n' "$M" "$M" >"$repo/platform/go.mod"
expect fail 'platform/go.mod requires bot/operator'

# A module path boundary is exact: bot/apix is not bot/api, and botx is
# not under bot/.
clean
printf 'package p\n\nimport _ "%s/bot/apix"\n' "$M" >"$repo/platform/q.go"
expect fail 'bot/apix passed as bot/api'
clean
printf 'package a\n\nimport _ "%s/botx/y"\n' "$M" >"$repo/bot/internal/b.go"
expect fail 'botx passed as under bot/'

# Paths the rule allows.
clean
printf 'package a\n\nimport _ "%s/bot/operator/pkg"\n\n// "%s/lib/grn" in a comment\n' "$M" "$M" >"$repo/bot/internal/b.go"
expect pass 'a bot-internal import, and a path in a comment'

[ "$failed" -eq 0 ] || {
	echo "bot-boundary-test: $failed failures over $cases cases" >&2
	exit 1
}
echo "bot-boundary-test: $cases cases passed, read against $root/tooling/ci/bot-boundary.sh"
