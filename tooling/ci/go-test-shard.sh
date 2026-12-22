#!/bin/sh
# Runs one Go test package in shards, and checks that the shards
# together ran every test of it once.
#
# Usage:
#   go-test-shard.sh run <k>of<n> <dir> <package> [go test flags]
#   go-test-shard.sh check <dir> <test file>...
#
# `run` lists the package's tests with `go test -list`, sorts them and
# takes every n-th from the k-th on, so a new test falls in exactly one
# shard with nothing to edit. It writes the names that finished,
# passed or failed, to <dir>/<k>of<n>.
#
# `check` reads every file in <dir> against the tests the given test
# files declare. It reads the source rather than asking `go test -list`
# again, so a test the listing lost is missing here and not from both
# sides. A test that skipped itself finished nowhere and is reported
# as missing.
set -eu

LC_ALL=C
export LC_ALL

fail() {
	echo "go-test-shard: $*" >&2
	exit 1
}

# indented: the lines of a file, each under the message it belongs to.
indented() { sed 's/^/  /' "$1" >&2; }

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT INT TERM

verb=${1:-}
case $verb in
run)
	test "$#" -ge 4 || fail 'usage: go-test-shard.sh run <k>of<n> <dir> <package> [go test flags]'
	shard=$2 dir=$3 pkg=$4
	shift 4
	k=${shard%of*} n=${shard#*of}
	case $k$n in *[!0-9]*) fail "$shard is not <k>of<n>" ;; esac
	test "$shard" = "${k}of$n" && test -n "$k" && test -n "$n" || fail "$shard is not <k>of<n>"
	test "$k" -ge 1 && test "$k" -le "$n" || fail "there is no shard $shard"

	go test -list . "$pkg" >"$scratch/list" || fail "go test -list failed on $pkg: $(cat "$scratch/list")"
	grep -E '^(Test|Example|Fuzz)' "$scratch/list" | sort >"$scratch/all" || true
	awk -v k="$k" -v n="$n" 'NR % n == k % n' "$scratch/all" >"$scratch/given"
	given=$(wc -l <"$scratch/given" | tr -d ' ')
	echo "go-test-shard: shard $shard of $pkg: $given of the $(wc -l <"$scratch/all" | tr -d ' ') tests go test -list names, one in $n by name"
	test "$given" -gt 0 || fail "shard $shard has no test to run"

	# The pipe's status is tee's, so go test's is kept in a file.
	{
		status=0
		go test -count=1 -v "$@" -run "^($(paste -sd '|' "$scratch/given"))\$" "$pkg" 2>&1 || status=$?
		echo "$status" >"$scratch/status"
	} | tee "$scratch/log"

	mkdir -p "$dir"
	sed -nE 's/^--- (PASS|FAIL): ([^ ]+) .*/\2/p' "$scratch/log" | sort >"$dir/$shard"
	echo "go-test-shard: shard $shard ran $(wc -l <"$dir/$shard" | tr -d ' ') of its $given tests; the slowest:"
	sed -nE 's/^--- (PASS|FAIL): ([^ ]+) \(([0-9.]+)s\)$/\3s \2/p' "$scratch/log" | sort -rn | head -10 | sed 's/^/  /'
	if test "$(cat "$scratch/status")" != 0; then
		grep -E '^[[:space:]]*--- FAIL: ' "$scratch/log" >&2 || true
		fail "go test failed in shard $shard"
	fi
	cmp -s "$scratch/given" "$dir/$shard" || {
		comm -3 "$scratch/given" "$dir/$shard" >"$scratch/differ"
		indented "$scratch/differ"
		fail "shard $shard did not run each of its tests once; the names above differ"
	}
	;;
check)
	test "$#" -ge 3 || fail 'usage: go-test-shard.sh check <dir> <test file>...'
	dir=$2
	shift 2
	# TestMain takes a *testing.M and is no test.
	sed -nE '/\*testing\.M\)/!s/^func ((Test|Example|Fuzz)[A-Za-z0-9_]*)\(.*/\1/p' "$@" | sort >"$scratch/declared"
	declared=$(wc -l <"$scratch/declared" | tr -d ' ')
	test "$declared" -gt 0 || fail "the $# test files declare no test"
	find "$dir" -type f >"$scratch/shards" || fail "cannot read $dir"
	test -s "$scratch/shards" || fail "$dir holds no shard's record"
	while read -r f; do cat "$f"; done <"$scratch/shards" | sort >"$scratch/ran"
	uniq "$scratch/ran" >"$scratch/once"

	failed=0
	report() {
		test -s "$1" || return 0
		failed=1
		echo "go-test-shard: $(wc -l <"$1" | tr -d ' ') tests $2:" >&2
		indented "$1"
	}
	comm -23 "$scratch/declared" "$scratch/once" >"$scratch/missing"
	uniq -d "$scratch/ran" >"$scratch/twice"
	comm -13 "$scratch/declared" "$scratch/once" >"$scratch/unknown"
	report "$scratch/missing" 'ran in no shard'
	report "$scratch/twice" 'ran more than once'
	report "$scratch/unknown" 'ran and are declared in no file given'
	test "$failed" = 0 || exit 1
	echo "go-test-shard: $(wc -l <"$scratch/shards" | tr -d ' ') shards ran each of the $declared tests declared in $# files once"
	;;
*) fail 'usage: go-test-shard.sh run|check ...' ;;
esac
