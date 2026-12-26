#!/bin/sh
# Checks tooling/ci/go-test-shard.sh on a scratch package: that the
# shards split its tests with none left out or run twice, a new test
# included, and that `check` fails on a test that ran in no shard, ran
# twice, skipped itself or is declared nowhere.
set -eu

script=$(pwd)/tooling/ci/go-test-shard.sh
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT INT TERM

# The scratch module is no member of this repository's workspace.
GOWORK=off
export GOWORK
mkdir "$scratch/pkg"
cd "$scratch/pkg"
printf 'module example.com/sharded\n\ngo 1.25\n' >go.mod
cat >a_test.go <<'GO'
package sharded

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(m.Run()) }

func TestA(t *testing.T) { t.Run("sub", func(*testing.T) {}) }
func TestB(*testing.T)   {}
func TestBroken(t *testing.T) {
	if os.Getenv("BREAK") != "" {
		t.Fatal("broken")
	}
}
func TestSkipped(t *testing.T) {
	if os.Getenv("SKIP") != "" {
		t.Skip("skipped")
	}
}

func BenchmarkA(*testing.B) {}
GO

cases=0
failed=0
out=$scratch/out
fail() {
	echo "go-test-shard-test: $1: $(cat "$out")" >&2
	failed=$((failed + 1))
}
passes() {
	what=$1
	shift
	cases=$((cases + 1))
	"$@" >"$out" 2>&1 || fail "$what: expected a pass"
}
# refuses <what> <a line the output holds> <command>...
refuses() {
	what=$1 line=$2
	shift 2
	cases=$((cases + 1))
	if "$@" >"$out" 2>&1; then
		fail "$what: expected a failure"
	else
		grep -qxF -- "$line" "$out" || fail "$what: expected the line '$line'"
	fi
}

ran=$scratch/ran
for k in 1 2 3; do passes "shard $k" "$script" run "${k}of3" "$ran" . -timeout 1m; done
passes 'three shards' "$script" check "$ran" a_test.go
grep -qxF 'shards-ran: 3 shards ran each of the 4 tests declared once' "$out" \
	|| fail 'the count is not reported'

mv "$ran/2of3" "$scratch/kept"
refuses 'a shard left out' '  TestB' "$script" check "$ran" a_test.go
cp "$scratch/kept" "$ran/2of3"
cp "$scratch/kept" "$ran/again"
refuses 'a test run twice' 'shards-ran: 1 tests ran more often than declared:' "$script" check "$ran" a_test.go
echo TestGone >"$ran/again"
refuses 'a test no file declares' 'shards-ran: 1 tests ran and are declared nowhere:' \
	"$script" check "$ran" a_test.go
rm "$ran/again"

printf 'package sharded\n\nimport "testing"\n\nfunc TestAdded(*testing.T) {}\n' >b_test.go
refuses 'a test added after the shards ran' '  TestAdded' "$script" check "$ran" a_test.go b_test.go
rm -r "$ran"
for k in 1 2 3; do passes "shard $k with a new test" "$script" run "${k}of3" "$ran" .; done
passes 'three shards with a new test' "$script" check "$ran" a_test.go b_test.go

refuses 'a skipped test' 'go-test-shard: shard 1of1 did not run each of its tests once; the names above differ' \
	env SKIP=1 "$script" run 1of1 "$scratch/skipped" .
refuses 'a failing test' 'go-test-shard: go test failed in shard 1of1' \
	env BREAK=1 "$script" run 1of1 "$scratch/broken" .
refuses 'a shard with no test' 'go-test-shard: shard 6of6 has no test to run' \
	"$script" run 6of6 "$scratch/empty" .
passes 'a shard of the tests a pattern names' env GO_TEST_SHARD_MATCH='^(TestA|TestB)$' \
	"$script" run 1of1 "$scratch/matched" .
printf 'TestA\nTestB\n' | cmp -s - "$scratch/matched/1of1" || fail 'the pattern did not narrow the shard'
refuses 'a shard past the last' 'go-test-shard: there is no shard 4of3' "$script" run 4of3 "$ran" .
mkdir "$scratch/none"
refuses 'no record at all' "shards-ran: $scratch/none holds no shard's record" \
	"$script" check "$scratch/none" a_test.go

[ "$failed" -eq 0 ] || {
	echo "go-test-shard-test: $failed failures over $cases cases" >&2
	exit 1
}
echo "go-test-shard-test: $cases cases passed, read against $script"
