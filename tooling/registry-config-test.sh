#!/bin/sh
# Tests tooling/registry-config.sh: each of the three configuration
# values missing is named and fails the run, a malformed OCI_REGISTRY is
# refused, a good one is written to $GITHUB_OUTPUT as `registry` and
# `host`, and no credential is ever printed.
set -eu

script=$(pwd)/tooling/registry-config.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
cases=0

run() {
	: >"$tmp/gh"
	env -i PATH="$PATH" GITHUB_OUTPUT="$tmp/gh" "$@" "$script" >"$tmp/out" 2>&1
}

fail() {
	echo "registry-config-test: $1" >&2
	sed 's/^/  | /' "$tmp/out" >&2
	exit 1
}

refused() {
	want=$1
	shift
	cases=$((cases + 1))
	if run "$@"; then fail "accepted $*"; fi
	grep -Fq -- "$want" "$tmp/out" || fail "refused without naming: $want"
	[ ! -s "$tmp/gh" ] || fail "a refusal wrote an output"
	! grep -Fq 'secret-pass' "$tmp/out" || fail "a credential was printed"
}

accepted() {
	reg=$1 host=$2
	shift 2
	cases=$((cases + 1))
	run "$@" || fail "refused $*"
	grep -Fxq "registry=$reg" "$tmp/gh" && grep -Fxq "host=$host" "$tmp/gh" \
		|| fail "outputs were: $(cat "$tmp/gh")"
	! grep -Fq 'secret-pass' "$tmp/out" || fail "a credential was printed"
}

R=OCI_REGISTRY=reg.example:5000/team U=OCI_REGISTRY_USERNAME=user P=OCI_REGISTRY_PASSWORD=secret-pass

accepted reg.example:5000/team reg.example:5000 $R $U $P
accepted reg.example reg.example OCI_REGISTRY=reg.example $U $P
accepted reg.example:5000/team reg.example:5000 OCI_REGISTRY=reg.example:5000/team/ $U $P

refused 'not configured: OCI_REGISTRY OCI_REGISTRY_USERNAME OCI_REGISTRY_PASSWORD' env
refused 'not configured: OCI_REGISTRY' $U $P
refused 'not configured: OCI_REGISTRY_USERNAME' $R $P
refused 'not configured: OCI_REGISTRY_PASSWORD' $R $U
refused 'not configured: OCI_REGISTRY' OCI_REGISTRY= $U $P

for bad in https://reg.example 'reg example' /reg.example user@reg.example; do
	refused 'must be host or host/prefix' OCI_REGISTRY="$bad" $U $P
done

echo "registry-config-test: $cases cases passed, read against $script"
