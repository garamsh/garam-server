#!/bin/sh
# Checks that tooling/ci/enqueue.sh names the reviewed head to GitHub and
# asks nothing without one. A `gh` of its own on PATH keeps what it was
# asked, so nothing here reaches GitHub.
set -eu

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT INT TERM
cat >"$scratch/gh" <<'GH'
#!/bin/sh
printf '%s\n' "$*" >>"$ASKED"
echo NODE
GH
chmod +x "$scratch/gh"
PATH=$scratch:$PATH
export PATH ASKED="$scratch/asked"
head=1111111111111111111111111111111111111111

fail() { echo "enqueue-test: $1" >&2; exit 1; }
refused() {
	tooling/ci/enqueue.sh "$@" >/dev/null 2>&1 && fail "'$*' was not refused"
	test ! -e "$ASKED" || fail "'$*' reached GitHub: $(cat "$ASKED")"
}
refused
refused 12
refused 12 ''
refused 12 1111111
refused 12 dev
refused "$head" 12
refused 12 "$head" more

tooling/ci/enqueue.sh 12 "$head" >/dev/null || fail 'a pull request and its head were refused'
grep -qF "head=$head" "$ASKED" || fail "the head was not sent: $(cat "$ASKED")"
# The dollar sign is GraphQL's.
# shellcheck disable=SC2016
grep -qF 'expectedHeadOid: $head' "$ASKED" || fail "GitHub was not asked to hold the head: $(cat "$ASKED")"
echo 'enqueue-test: 8 cases passed'
