#!/bin/sh
# Checks which tags tooling/image-build.sh accepts for a development
# build (ADR-0071), that it names the repository the release publishes
# to (ADR-0134), and that a refused one reaches no build.
# Each case runs the script in a scratch repository holding this
# tree's copy of it and of .github/workflows/release.yml, committed
# once, with a `docker` on PATH that records its arguments: the tree is
# clean whatever state this one is in, and nothing reaches a daemon.
#
# Every refusal is read beside a control the same mechanism accepts,
# so a script refusing everything fails here as surely as one refusing
# nothing.
set -eu

root=$(pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT INT TERM

repo=$scratch/repo
mkdir -p "$repo/tooling" "$repo/.github/workflows" "$scratch/bin"
cp tooling/image-build.sh "$repo/tooling/"
cp .github/workflows/release.yml "$repo/.github/workflows/"
git -C "$repo" init -q
git -C "$repo" -c user.name=test -c user.email=test@invalid add -A
git -C "$repo" -c user.name=test -c user.email=test@invalid commit -qm scratch
head=$(git -C "$repo" rev-parse HEAD)
short=$(printf '%s' "$head" | cut -c1-12)

# Records each call and answers `image inspect` with a fixed id.
cat >"$scratch/bin/docker" <<'EOF'
#!/bin/sh
echo "$*" >>"$DOCKER_LOG"
[ "$1" != image ] || echo sha256:0
EOF
chmod +x "$scratch/bin/docker"

cases=0
failed=0
out=$scratch/out
log=$scratch/docker.log

run() {
	: >"$log"
	(cd "$repo" && PATH="$scratch/bin:$PATH" DOCKER_LOG="$log" \
		tooling/image-build.sh "$@") >"$out" 2>&1
}

fail() {
	echo "image-build-test: $1" >&2
	sed 's/^/  | /' "$out" >&2
	failed=$((failed + 1))
}

# refused <reason in output> <args...>: exits non-zero, says why, and
# calls docker not once.
refused() {
	want=$1
	shift
	cases=$((cases + 1))
	if run "$@"; then
		fail "accepted $*"
	elif ! grep -Fq -- "$want" "$out"; then
		fail "refused $* without naming: $want"
	elif [ -s "$log" ]; then
		fail "refused $* after calling docker: $(cat "$log")"
	fi
}

# accepted <expected line> <args...>: exits zero and prints the line.
accepted() {
	want=$1
	shift
	cases=$((cases + 1))
	if ! run "$@"; then
		fail "refused $*"
	elif ! grep -Fxq -- "$want" "$out"; then
		fail "$* did not print: $want"
	fi
}

reg=registry.invalid

# Every image the release publishes, under the repository it publishes
# to. A development build takes those repositories in the registry it
# is given, and its tag alone says it is not a release.
for repository in garam/server garam/console garam/site garam/policy; do
	accepted ". $repository:ci" --names
	accepted ". $reg/$repository:$short" --names --registry "$reg"
done

# A release version against the prerelease it is one suffix from.
refused 'is a release version' --names --registry "$reg" --tag 1.2.3
refused 'is a release version' --registry "$reg" --tag 1.2.3
refused 'is a release version' --registry "$reg" --tag v1.2.3
accepted ". $reg/garam/server:1.2.3-wip.1" --names --registry "$reg" --tag 1.2.3-wip.1

# The pre-releases a release takes (ADR-0432) are prereleases
# too, so what keeps a development build off them is the refusal. Each
# is read beside the neighbouring prerelease of another line, which the
# same mechanism accepts.
for tag in 0.1.0-dev.16 0.1.0-rc.1 0.1.0-dev.0 0.1.0-dev.1.2 0.1.0-rc.x 0.1.1-dev.1 0.1.12-rc.3 0.2.0-dev.1 0.2.0-rc.1 1.0.0-dev.1; do
	refused 'is a release tag form' --names --registry "$reg" --tag "$tag"
	refused 'is a release tag form' --registry "$reg" --tag "$tag"
done
for tag in 0.1.0-wip.1 0.1.0-devx.1 0.1.1-wip.1 0.2.0-wip.1 1.0.0-devx.1; do
	accepted ". $reg/garam/server:$tag" --names --registry "$reg" --tag "$tag"
done
refused 'is a release version' --names --registry "$reg" --tag 0.1.0
refused 'is a release version' --names --registry "$reg" --tag 0.9.0
accepted ". $reg/garam/server:1.2.3-0.dev.x-1" --names --registry "$reg" --tag 1.2.3-0.dev.x-1

# A commit prefix names HEAD or is refused.
refused 'is not a prefix of HEAD' --names --registry "$reg" --tag 0000000
accepted ". $reg/garam/server:$head" --names --registry "$reg" --tag "$head"
accepted ". $reg/garam/server:$(printf '%s' "$head" | cut -c1-7)" \
	--names --registry "$reg" --tag "$(printf '%s' "$head" | cut -c1-7)"

# Anything else is refused.
for tag in latest ci dev 1.2.3-01 1.2.3+build 1.2.3- v1.2.3-rc.1 1.2 \
	"$(printf '%s' "$head" | cut -c1-6)" "$(printf '%s' "$head" | tr a-f A-F)"; do
	refused 'is neither a commit prefix' --names --registry "$reg" --tag "$tag"
done

# A tag needs the registry it is for; a registry is a host alone.
refused 'names the registry it is for' --names --tag 1.2.3-wip.1
refused 'is not a host[:port]' --names --registry "$reg/garam"
accepted ". $reg:5000/garam/server:1.2.3-wip.1" --names --registry "$reg:5000" --tag 1.2.3-wip.1

# The build itself: labels name HEAD and the tag, and a tree that is
# not HEAD is refused before docker is called.
cases=$((cases + 1))
if ! run --registry "$reg" --tag 1.2.3-wip.1; then
	fail 'refused a clean development build'
elif ! grep -Fq -- "build -t $reg/garam/server:1.2.3-wip.1 -f deploy/local/Dockerfile " "$log" \
	|| ! grep -Fq -- "build -t $reg/garam/console:1.2.3-wip.1 -f deploy/local/Dockerfile.web --build-arg APP=platform-web " "$log" \
	|| ! grep -Fq -- "build -t $reg/garam/site:1.2.3-wip.1 -f deploy/local/Dockerfile.web --build-arg APP=site-web " "$log" \
	|| ! grep -Fq -- "build -t $reg/garam/policy:1.2.3-wip.1 -f deploy/local/Dockerfile.policy --build-arg IMAGE_REVISION=$head " "$log" \
	|| ! grep -Fq -- "--build-arg IMAGE_REVISION=$head --build-arg IMAGE_VERSION=1.2.3-wip.1 " "$log"; then
	fail "built with other arguments: $(cat "$log")"
elif [ "$(grep -c '^build ' "$log")" != 4 ]; then
	fail "built other than the four images a release publishes: $(cat "$log")"
fi
touch "$repo/untracked"
refused 'differs from HEAD' --registry "$reg" --tag 1.2.3-wip.1
rm "$repo/untracked"

# A `git` whose status fails and prints nothing, every other command
# reaching the real one: the failure is refused, not read as clean,
# and the same wrapper with status passed through builds.
realgit=$(command -v git)
cat >"$scratch/bin/git" <<EOF
#!/bin/sh
[ "\$1" != status ] || [ -z "\${GIT_STATUS_FAILS:-}" ] || exit 128
exec "$realgit" "\$@"
EOF
chmod +x "$scratch/bin/git"
GIT_STATUS_FAILS=1
export GIT_STATUS_FAILS
refused 'git status failed' --registry "$reg" --tag 1.2.3-wip.1
unset GIT_STATUS_FAILS
cases=$((cases + 1))
if ! run --registry "$reg" --tag 1.2.3-wip.1 || ! grep -q '^build ' "$log"; then
	fail 'refused a clean build through the git wrapper'
fi
rm "$scratch/bin/git"

# The check's build passes neither per-run argument.
cases=$((cases + 1))
if ! run; then
	fail 'refused the check build'
elif ! grep -Fq -- 'build -t garam/server:ci -f deploy/local/Dockerfile .' "$log" \
	|| grep -q IMAGE_ "$log"; then
	fail "check build ran other arguments: $(cat "$log")"
fi

# `gha` reads the layer cache and writes nothing to it, and `gha-write`
# does both; each image has the scope its repository names.
cases=$((cases + 1))
if ! run --cache gha; then
	fail 'refused --cache gha'
elif [ "$(grep -c -- '--cache-from type=gha,scope=garam/' "$log")" != 4 ] || grep -q -- '--cache-to' "$log"; then
	fail "--cache gha did not read four scopes and write none: $(cat "$log")"
fi
cases=$((cases + 1))
if ! run --cache gha-write; then
	fail 'refused --cache gha-write'
elif ! grep -Fq -- '--cache-from type=gha,scope=garam/policy --cache-to type=gha,mode=max,scope=garam/policy ' "$log" \
	|| [ "$(grep -c -- '--cache-to' "$log")" != 4 ]; then
	fail "--cache gha-write did not write four scopes: $(cat "$log")"
fi
refused '--cache takes gha or gha-write' --cache local

# --only builds the one image named and refuses one no release builds.
cases=$((cases + 1))
if ! run --only garam/policy; then
	fail 'refused --only garam/policy'
elif [ "$(grep '^build ' "$log")" != 'build -t garam/policy:ci -f deploy/local/Dockerfile.policy .' ]; then
	fail "--only garam/policy built other than that image: $(cat "$log")"
fi
refused 'builds no image into garam/gone' --only garam/gone

# Every image a release builds is one CI builds: the root Makefile's
# image-check has an entry for each.
cases=$((cases + 1))
for image in $(tooling/image-build.sh --names | sed 's|.* garam/\(.*\):.*|\1|'); do
	grep -q "^IMAGE_CHECK_$image := .*IMAGE_ONLY=garam/$image\$" Makefile \
		|| fail "the root Makefile has no IMAGE_CHECK_$image, so no pull request builds garam/$image"
done

[ "$failed" -eq 0 ] || {
	echo "image-build-test: $failed of $cases cases failed" >&2
	exit 1
}
echo "image-build-test: $cases cases passed, read against $root/.github/workflows/release.yml"
