#!/bin/sh
# Checks which caches tooling/ci/cache-prune.sh deletes, against a `gh`
# of the test's own that answers a fixed list and records each deletion.
set -eu

guard=tooling/ci/cache-prune.sh
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT INT TERM

a=$(printf '%064d' 0 | tr 0 a)
b=$(printf '%064d' 0 | tr 0 b)

# The list is newest first, as the script asks for it.
cat >"$dir/list" <<LIST
1 1000 go-$a
2 1000 cargo-$a
3 1000 go-$b
4 1000 pnpm-$a
5 1000 pnpm-lockfile-verified-Linux-x64-$a
6 1000 pnpm-lockfile-verified-Linux-x64-$b
7 1000 buildkit-blob-1-sha256:$a
8 1000 buildkit-blob-1-sha256:$b
9 1000 cargo-$b
10 1000 pnpm-$b
11 1000 go-cafe
12 1000 go-cafe
LIST

cat >"$dir/gh" <<'GH'
#!/bin/sh
case "$*" in
*'-X DELETE'*) for last; do :; done; echo "${last##*/}" >>"$FAKE_DIR/deleted" ;;
*'ref=refs/heads/dev&sort=created_at&direction=desc'*)
	test -z "${FAKE_FAIL:-}" || exit 1
	cat "$FAKE_DIR/list"
	;;
*) echo "fake gh: a list not of dev's, newest first: $*" >&2; exit 1 ;;
esac
GH
chmod +x "$dir/gh"

run() { PATH="$dir:$PATH" FAKE_DIR="$dir" GITHUB_REPOSITORY=o/r "$guard"; }

fail() { echo "cache-prune-test: $1" >&2; exit 1; }

: >"$dir/deleted"
run >"$dir/out" || fail "the run failed"
got=$(tr '\n' ' ' <"$dir/deleted")
test "$got" = '3 9 10 ' || fail "deleted '$got', where the older go, cargo and pnpm are 3, 9 and 10"

# A list that cannot be read deletes nothing and fails.
: >"$dir/deleted"
FAKE_FAIL=1 run >"$dir/out" 2>&1 && fail "a failed list passed"
test ! -s "$dir/deleted" || fail "a failed list deleted something"

echo 'cache-prune-test: 2 cases passed'
