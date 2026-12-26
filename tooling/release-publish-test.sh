#!/bin/sh
# Checks tooling/release-publish.sh (ADR-0231) against a stand-in curl
# and a stand-in S3 client on the PATH: what it sends and in what order,
# and that it sends nothing when a file is already published,
# unanswerable, or when the public index is not an index. Every refusal
# is read beside the accepted control one edit away.
set -eu

root=$(pwd)
script=$root/tooling/release-publish.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT INT TERM

mkdir "$work/bin" "$work/dist"
printf 'deb' >"$work/dist/garam_0.1.0_amd64.deb"
printf 'arch' >"$work/dist/garam-0.1.0-x86_64.pkg.tar.zst"

# The stand-in curl answers from $work/answers: "<url> <status>", the
# body of an index from $work/index-body. Anything unlisted is a 500.
cat >"$work/bin/curl" <<'STUB'
#!/bin/sh
out=; url=
while [ $# -gt 0 ]; do
	case $1 in
	--output) out=$2; shift ;;
	--silent | --show-error | --head) ;;
	--write-out) shift ;;
	*) url=$1 ;;
	esac
	shift
done
status=$(grep -F "$url " "$STUB_DIR/answers" | head -n 1 | cut -d' ' -f2)
status=${status:-500}
if [ -n "$out" ] && [ "$out" != /dev/null ]; then cp "$STUB_DIR/index-body" "$out"; fi
printf '%s' "$status"
STUB
cat >"$work/bin/aws" <<'STUB'
#!/bin/sh
echo "$*" >>"$STUB_DIR/aws.log"
echo "${AWS_MAX_ATTEMPTS:-}" >>"$STUB_DIR/attempts.log"
STUB
chmod +x "$work/bin/curl" "$work/bin/aws"

cases=0
failed=0
fail() {
	echo "release-publish-test: $1" >&2
	failed=$((failed + 1))
}

# run <dist> <answers>: runs the script, leaving its status in $status
# and what it sent in aws.log.
run() {
	cases=$((cases + 1))
	: >"$work/aws.log"
	printf '%s' "$2" >"$work/answers"
	if env PATH="$work/bin:$PATH" STUB_DIR="$work" \
		RELEASES_ENDPOINT=https://s3.test RELEASES_BUCKET=releases RELEASES_PUBLIC=https://dl.test \
		AWS_ACCESS_KEY_ID=k AWS_SECRET_ACCESS_KEY=s \
		"$script" 0.1.0 false "$1" >"$work/out" 2>&1; then
		status=0
	else
		status=$?
	fi
}

free='https://dl.test/garam/0.1.0/garam_0.1.0_amd64.deb 404
https://dl.test/garam/0.1.0/garam-0.1.0-x86_64.pkg.tar.zst 404
'
printf '{"releases":[]}' >"$work/index-body"

# Control: files free, no index yet. Both files, then the index last.
run "$work/dist" "${free}https://dl.test/garam/index.json 404
"
test "$status" -eq 0 || fail "the accepted release was refused"
test "$(grep -c 's3 cp' "$work/aws.log")" -eq 3 || fail "expected three uploads"
grep -qx 'configure set default.s3.max_concurrent_requests 4' "$work/aws.log" || fail "the concurrency was not set"
grep -qx 10 "$work/attempts.log" || fail "the uploads were not tried ten times"
tail -n 1 "$work/aws.log" | grep -q 's3://releases/garam/index.json' || fail "the index was not last"
grep -q -- '--endpoint-url https://s3.test' "$work/aws.log" || fail "the endpoint was not used"

for f in garam_0.1.0_amd64.deb garam-0.1.0-x86_64.pkg.tar.zst; do
	grep "garam/0.1.0/$f" "$work/aws.log" | grep -q -- "--cache-control public, max-age=31536000, immutable" ||
		fail "$f was not marked immutable"
done
tail -n 1 "$work/aws.log" | grep -q -- "--cache-control public, max-age=60" || fail "the index was not marked max-age=60"

# A 200 index that is an index is read; the new release is added.
run "$work/dist" "${free}https://dl.test/garam/index.json 200
"
test "$status" -eq 0 || fail "a valid public index was refused"

# Refusals, each sending nothing.
refused() {
	test "$status" -ne 0 || fail "$1: accepted"
	test ! -s "$work/aws.log" || fail "$1: something was sent"
}
run "$work/dist" "https://dl.test/garam/0.1.0/garam_0.1.0_amd64.deb 200
https://dl.test/garam/0.1.0/garam-0.1.0-x86_64.pkg.tar.zst 404
https://dl.test/garam/index.json 404
"
refused "a file already published"
run "$work/dist" "https://dl.test/garam/0.1.0/garam_0.1.0_amd64.deb 403
https://dl.test/garam/0.1.0/garam-0.1.0-x86_64.pkg.tar.zst 404
https://dl.test/garam/index.json 404
"
refused "an unanswerable name"
run "$work/dist" "${free}https://dl.test/garam/index.json 503
"
refused "an unreadable index"
printf '' >"$work/index-body"
run "$work/dist" "${free}https://dl.test/garam/index.json 200
"
refused "a 200 index with an empty body"
printf '<html>' >"$work/index-body"
run "$work/dist" "${free}https://dl.test/garam/index.json 200
"
refused "a 200 index that is not JSON"

if env -u AWS_SECRET_ACCESS_KEY PATH="$work/bin:$PATH" STUB_DIR="$work" \
	RELEASES_ENDPOINT=x RELEASES_BUCKET=x RELEASES_PUBLIC=x AWS_ACCESS_KEY_ID=k \
	"$script" 0.1.0 false "$work/dist" >/dev/null 2>&1; then
	fail "an unset key was accepted"
fi

test "$failed" -eq 0 || exit 1
echo "release-publish-test: $cases runs ok"
