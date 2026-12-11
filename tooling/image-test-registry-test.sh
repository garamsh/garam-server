#!/bin/sh
# Checks what tooling/image-test-push.sh and tooling/image-test-pin.sh
# refuse (ADR-0093), and that each refusal made before the registry is
# read calls no `docker`. Each case runs the scripts in a scratch
# repository holding this tree's copies of them, committed once, with
# stand-ins for the build and its check, and a `docker` on PATH that
# records its arguments and answers from a directory standing in for
# the registry: nothing reaches a registry or a daemon, and the tree is
# clean whatever state this one is in.
#
# Every refusal is read beside a control the same script accepts, so
# a script refusing everything fails here as surely as one refusing
# nothing.
set -eu

root=$(pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT INT TERM

repo=$scratch/repo
bin=$scratch/bin
registry=$scratch/registry
mkdir -p "$repo/tooling" "$repo/platform/tests/image" "$bin" "$registry"
cp tooling/image-test-push.sh tooling/image-test-pin.sh "$repo/tooling/"
# The build and its check: each records that it ran, and the check
# fails when CHECK_FAILS is set.
cat >"$repo/tooling/image-test.sh" <<'EOF'
#!/bin/sh
echo "build $*" >>"$CALLS"
EOF
cat >"$repo/platform/tests/image/test-image.sh" <<'EOF'
#!/bin/sh
echo "check $*" >>"$CALLS"
[ -z "${CHECK_FAILS:-}" ] || { echo 'test-image-e2e: stand-in check failed' >&2; exit 1; }
EOF
chmod +x "$repo/tooling/image-test.sh" "$repo/platform/tests/image/test-image.sh"
git -C "$repo" init -q
git -C "$repo" -c user.name=test -c user.email=test@invalid add -A
git -C "$repo" -c user.name=test -c user.email=test@invalid commit -qm scratch
head=$(git -C "$repo" rev-parse HEAD)
short=$(printf '%s' "$head" | cut -c1-12)

# A tag in the registry is a file <tag>.digest. READ_FAILS makes every
# read fail as a registry that cannot be reached or a missing login
# does; READ_MISSING_AS names the text a read of an absent tag fails
# with. CREATE_FAILS makes the tag move fail as an immutable tag does,
# and CREATE_STORES stores another digest than the source's.
# READBACK_FAILS fails every read once a push or a create has written
# the .written marker. A push stores sha256:pushed under the tag it
# names, and the local image reports PUSH_REPORTS as its repository
# digest.
cat >"$bin/docker" <<'EOF'
#!/bin/sh
echo "docker $*" >>"$CALLS"
case $1 in
buildx)
	case $3 in
	inspect)
		eval "ref=\${$#}"
		tag=${ref##*:}
		[ -z "${READ_FAILS:-}" ] || { echo 'error: failed to do request: dial tcp: connection refused' >&2; exit 1; }
		[ -z "${READBACK_FAILS:-}" ] || [ ! -f "$REGISTRY/.written" ] || { echo 'error: connection reset' >&2; exit 1; }
		if [ -f "$REGISTRY/$tag.digest" ]; then
			cat "$REGISTRY/$tag.digest"
		else
			echo "${READ_MISSING_AS:-$ref: not found}" >&2
			exit 1
		fi
		;;
	create)
		[ -z "${CREATE_FAILS:-}" ] || { echo 'denied: tag is immutable' >&2; exit 1; }
		new=${5##*:}
		src=${6##*:}
		echo "${CREATE_STORES:-$(cat "$REGISTRY/$src.digest")}" >"$REGISTRY/$new.digest"
		: >"$REGISTRY/.written"
		;;
	esac
	;;
push)
	echo sha256:pushed >"$REGISTRY/${2##*:}.digest"
	: >"$REGISTRY/.written"
	;;
image)
	eval "ref=\${$#}"
	echo "${ref%:*}@${PUSH_REPORTS:-sha256:pushed}"
	;;
login)
	[ -z "${LOGIN_FAILS:-}" ]
	;;
esac
EOF
chmod +x "$bin/docker"

registry_host=registry.example:5000/prefix
repo_ref=$registry_host/garam/test
want=sha256:want
cases=0
failed=0
out=$scratch/out
calls=$scratch/calls

# reset clears the registry and holds an image of $head in it, under
# its first twelve hex digits, unless told `empty`.
reset() {
	rm -f "$registry"/* "$registry/.written"
	[ "${1:-}" = empty ] && return
	echo "$want" >"$registry/$short.digest"
}

run() {
	: >"$calls"
	(cd "$repo" && PATH="$bin:$PATH" CALLS="$calls" REGISTRY="$registry" \
		OCI_REGISTRY="${OCI_REGISTRY-$registry_host}" "$@") >"$out" 2>&1
}

fail() {
	echo "image-test-registry-test: $1" >&2
	sed 's/^/  | /' "$out" >&2
	failed=$((failed + 1))
}

# refused <reason in output> <command...>: exits non-zero and says why.
refused() {
	want_line=$1
	shift
	cases=$((cases + 1))
	if run "$@"; then
		fail "accepted $*"
	elif ! grep -Fq -- "$want_line" "$out"; then
		fail "refused $* without naming: $want_line"
	fi
}

# untouched <reason in output> <command...>: refused before either
# `docker` is called.
untouched() {
	before=$failed
	refused "$@"
	[ "$failed" -ne "$before" ] || [ ! -s "$calls" ] \
		|| fail "refused $* after calling: $(cat "$calls")"
}

# accepted <expected line> <command...>: exits zero and prints the line.
accepted() {
	want_line=$1
	shift
	cases=$((cases + 1))
	if ! run "$@"; then
		fail "refused $*"
	elif ! grep -Fxq -- "$want_line" "$out"; then
		fail "$* did not print: $want_line"
	fi
}

# with <VAR=value> <check...>: runs the check with VAR exported, and
# unset again after it.
with() {
	var=${1%%=*}
	export "$1"
	shift
	"$@"
	unset "$var"
}

called() {
	grep -Eq -- "$1" "$calls"
}

push=tooling/image-test-push.sh
pin=tooling/image-test-pin.sh

# test-image-push: the control checks HEAD under its full hash, pushes
# it under the first twelve digits, and reads the digest back.
reset empty
accepted "image-test-push: pushed $repo_ref:$short ($head), sha256:pushed" $push
cases=$((cases + 1))
called "^check $repo_ref:$head\$" && called "^docker push $repo_ref:$short\$" \
	|| fail "the push control did not check $repo_ref:$head and push $repo_ref:$short: $(cat "$calls")"

# Every registry call names the one repository, under the configured
# registry, and nothing else is pushed.
cases=$((cases + 1))
reads=$(grep -c '^docker buildx imagetools inspect ' "$calls" || true)
ours=$(grep '^docker buildx imagetools inspect ' "$calls" | grep -c -- " $repo_ref:$short\$" || true)
[ "$reads" -gt 0 ] && [ "$ours" -eq "$reads" ] \
	&& [ "$(grep -c '^docker push ' "$calls")" -eq 1 ] \
	|| fail "the push control reached another repository: $(cat "$calls")"

# Another registry is the configuration alone: the same script, run
# with another OCI_REGISTRY, reads and pushes under that one, and a
# trailing slash does not change the name.
reset empty
OCI_REGISTRY=other.example/team/ accepted "image-test-push: pushed other.example/team/garam/test:$short ($head), sha256:pushed" $push

# No registry configured is refused before anything is called, and so
# is an argument: the repository is not taken from the command line.
untouched 'OCI_REGISTRY (host or host/prefix) is not set' env OCI_REGISTRY= $push
untouched 'usage: tooling/image-test-push.sh' $push "$repo_ref"
untouched 'usage: tooling/image-test-push.sh' $push other.example/garam/test

touch "$repo/untracked"
reset empty
untouched 'differs from HEAD' $push
rm "$repo/untracked"
echo changed >>"$repo/tooling/image-test.sh"
untouched 'differs from HEAD' $push
git -C "$repo" checkout -q tooling/image-test.sh

# A `git` whose status fails and prints nothing, every other command
# reaching the real one: the failure is refused, not read as clean.
realgit=$(command -v git)
cat >"$bin/git" <<EOF
#!/bin/sh
[ "\$1" != status ] || exit 128
exec "$realgit" "\$@"
EOF
chmod +x "$bin/git"
untouched 'git status failed' $push
rm "$bin/git"

# A registry that cannot be read is refused, and never read as an
# absent tag: nothing is built or pushed.
reset empty
with READ_FAILS=1 refused "could not be read; log in to the registry" $push
cases=$((cases + 1))
! called '^(docker push|build) ' || fail "a push to an unreadable registry built or pushed: $(cat "$calls")"

reset
accepted "image-test-push: $repo_ref:$short is already in the repository, $want; nothing built" $push
cases=$((cases + 1))
! called '^(docker push|build) ' || fail "a commit already pushed was built or pushed again: $(cat "$calls")"

# Registries word an absent tag differently; each wording is one.
for missing in 'MANIFEST_UNKNOWN: manifest unknown' 'name unknown: repository not found' 'unexpected status 404 Not Found'; do
	reset empty
	READ_MISSING_AS=$missing accepted "image-test-push: pushed $repo_ref:$short ($head), sha256:pushed" $push
done

reset empty
with CHECK_FAILS=1 refused 'test-image-e2e: stand-in check failed' $push
cases=$((cases + 1))
! called '^docker push' || fail "an image whose check failed was pushed: $(cat "$calls")"

reset empty
with PUSH_REPORTS=sha256:other refused 'but the push reported sha256:other' $push

reset empty
with READBACK_FAILS=1 refused 'was pushed as sha256:pushed and could not be read back' $push

# test-image-pin: the control makes the tag from the commit's manifest,
# the commit named in full or by the twelve digits it is pushed under.
reset
accepted "image-test-pin: $repo_ref:pinned-consumer is $short, $want" $pin "$head" consumer
cases=$((cases + 1))
called "^docker buildx imagetools create --tag $repo_ref:pinned-consumer $repo_ref:$short\$" \
	|| fail "the pin control tagged another image: $(cat "$calls")"

cases=$((cases + 1))
! grep 'imagetools' "$calls" | grep -vq "$repo_ref" \
	|| fail "the pin control reached another repository: $(cat "$calls")"

untouched 'usage: tooling/image-test-pin.sh' $pin "$head"
untouched 'OCI_REGISTRY (host or host/prefix) is not set' env OCI_REGISTRY= $pin "$head" consumer
reset
accepted "image-test-pin: $repo_ref:pinned-consumer is $short, $want" $pin "$short" consumer
for commit in "$(printf '%s' "$head" | cut -c1-11)" "$(printf '%s' "$head" | tr a-f A-F)" "${head}0" ''; do
	untouched 'is not 12 to 40 lowercase hex digits' $pin "$commit" consumer
done
long=$(printf 'a%.0s' $(seq 122))
for consumer in Consumer -consumer consumer- 'consumer/x' '' "$long"; do
	untouched 'is not lowercase letters, digits and inner hyphens' $pin "$head" "$consumer"
done
accepted "image-test-pin: $repo_ref:pinned-$(printf 'a%.0s' $(seq 121)) is $short, $want" \
	$pin "$head" "$(printf 'a%.0s' $(seq 121))"

reset empty
refused 'push it first with make test-image-push' $pin "$head" consumer
with READ_FAILS=1 refused "could not be read; log in to the registry" $pin "$head" consumer

reset
echo "$want" >"$registry/pinned-consumer.digest"
accepted "image-test-pin: $repo_ref:pinned-consumer is already $short, $want" $pin "$head" consumer
cases=$((cases + 1))
! called 'imagetools create' || fail "a pin already in place was made again: $(cat "$calls")"

reset
echo sha256:older >"$registry/pinned-consumer.digest"
with CREATE_FAILS=1 refused 'moving pinned-consumer from sha256:older to' $pin "$head" consumer
cases=$((cases + 1))
grep -Fq 'tag immutability without an exception for pinned-* tags' "$out" \
	|| fail 'a refused move does not name tag immutability'
reset
with CREATE_FAILS=1 refused "the registry refused tagging $short as pinned-consumer" $pin "$head" consumer
cases=$((cases + 1))
! grep -Fq 'immutability' "$out" || fail 'a refused first pin names tag immutability'

reset
with READBACK_FAILS=1 refused "$repo_ref:pinned-consumer could not be read back" $pin "$head" consumer

reset
with CREATE_STORES=sha256:other refused "pinned-consumer resolves to sha256:other, not $short's $want" $pin "$head" consumer

[ "$failed" -eq 0 ] || {
	echo "image-test-registry-test: $failed of $cases cases failed" >&2
	exit 1
}
echo "image-test-registry-test: $cases cases passed, read against $root/tooling/image-test-push.sh and $root/tooling/image-test-pin.sh"
