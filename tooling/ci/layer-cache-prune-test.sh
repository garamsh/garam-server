#!/bin/sh
# Runs layer-cache-prune.sh against a `gh` that answers with a fixed list
# of versions and records what it is asked to delete.
set -eu

script=$(cd "$(dirname "$0")" && pwd)/layer-cache-prune.sh
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

# The real `gh` applies --jq itself, so the stub does it with `jq`.
cat >"$dir/gh" <<'STUB'
#!/bin/sh
set -eu
if [ "$2" = -X ]; then
	echo "$4" >>"$STUB_DIR/deleted"
	exit 0
fi
test "$2" = --paginate
echo "$3" >"$STUB_DIR/listed"
jq -r "$5" "$STUB_DIR/versions.json"
STUB
chmod +x "$dir/gh"

cat >"$dir/versions.json" <<'JSON'
[{"id": 1, "metadata": {"container": {"tags": ["server"]}}},
 {"id": 2, "metadata": {"container": {"tags": []}}},
 {"id": 3, "metadata": {"container": {"tags": ["policy"]}}},
 {"id": 4, "metadata": {"container": {"tags": []}}}]
JSON

run() {
	STUB_DIR=$dir PATH="$dir:$PATH" GITHUB_REPOSITORY=o/r GITHUB_REPOSITORY_OWNER=o "$script" >/dev/null
}

base='orgs/o/packages/container/r%2Flayer-cache/versions'
run
test "$(cat "$dir/listed")" = "$base?per_page=100"
printf '%s\n' "$base/2" "$base/4" | diff - "$dir/deleted" ||
	{ echo 'layer-cache-prune-test: deleted other versions than the untagged ones'; exit 1; }

rm "$dir/deleted"
echo '[]' >"$dir/versions.json"
run
test ! -e "$dir/deleted" ||
	{ echo 'layer-cache-prune-test: deleted from an empty package'; exit 1; }

echo 'layer-cache-prune-test: ok'
