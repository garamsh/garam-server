#!/bin/sh
# Fails unless the shards of a suite together ran every test it declares
# once.
#
# Usage: shards-ran.sh <declared> <dir>. <declared> holds one test name
# a line, a name declared twice standing twice; every file in <dir> is
# one shard's record, the names of the tests that finished in it.
set -eu

LC_ALL=C
export LC_ALL

fail() {
	echo "shards-ran: $*" >&2
	exit 1
}

test "$#" -eq 2 || fail 'usage: shards-ran.sh <declared> <dir>'
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT INT TERM

sort "$1" >"$scratch/declared"
declared=$(wc -l <"$scratch/declared" | tr -d ' ')
test "$declared" -gt 0 || fail 'the suite declares no test'
find "$2" -type f >"$scratch/shards" || fail "cannot read $2"
test -s "$scratch/shards" || fail "$2 holds no shard's record"
while read -r f; do cat "$f"; done <"$scratch/shards" | sort >"$scratch/ran"

failed=0
report() {
	test -s "$1" || return 0
	failed=1
	echo "shards-ran: $(wc -l <"$1" | tr -d ' ') tests $2:" >&2
	sed 's/^/  /' "$1" >&2
}
comm -23 "$scratch/declared" "$scratch/ran" >"$scratch/missing"
comm -13 "$scratch/declared" "$scratch/ran" | uniq >"$scratch/extra"
uniq "$scratch/declared" >"$scratch/names"
comm -12 "$scratch/extra" "$scratch/names" >"$scratch/twice"
comm -23 "$scratch/extra" "$scratch/names" >"$scratch/unknown"
report "$scratch/missing" 'ran in no shard'
report "$scratch/twice" 'ran more often than declared'
report "$scratch/unknown" 'ran and are declared nowhere'
test "$failed" = 0 || exit 1
echo "shards-ran: $(wc -l <"$scratch/shards" | tr -d ' ') shards ran each of the $declared tests declared once"
