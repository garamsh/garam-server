#!/bin/sh
# Prints the image version of a release tag, and refuses any tag that
# is not a release (ADR-0397). Its one caller is
# .github/workflows/release.yml, which runs it before anything is built.
#
# A release is `v0.1.N`, N zero or a positive integer, a development
# build of it `v0.1.N-dev.M` and a rehearsal candidate `v0.1.N-rc.M`, M
# a positive integer; neither number has a leading zero. The image
# version is the tag without its `v`, so `v0.1.1-dev.2` publishes
# `0.1.1-dev.2`. The repositories are IMMUTABLE, so a tag outside these
# forms is refused here rather than published under a name nothing can
# take back.
#
# With `--marks` it prints instead how the GitHub release is marked, as
# two `name=value` lines the workflow appends to its step outputs: a
# `-dev.M` or `-rc.M` release is a pre-release and not latest, and a
# `v0.1.N` is not a pre-release and is latest unless a higher `v0.1.N`
# is already tagged. It reads the tags of the repository it runs in, so
# the checkout holds them all. The one pattern below decides the form
# and the marks, so the workflow holds none.
set -eu

marks=false
if [ "${1-}" = --marks ]; then
	marks=true
	shift
fi

test $# -eq 1 \
	|| { echo 'release-version: takes one argument, the git tag name, after an optional --marks; nothing published' >&2; exit 2; }

tag=$1

refuse() {
	echo "release-version: tag $tag is not v0.1.N, v0.1.N-dev.M or v0.1.N-rc.M: nothing published (ADR-0397)" >&2
	exit 1
}

# grep reads a value line by line, so a tag holding a newline would
# match on one of its lines.
case $tag in
*'
'*) refuse ;;
esac

printf '%s' "$tag" | grep -Eq '^v0\.1\.(0|[1-9][0-9]*)(-(dev|rc)\.[1-9][0-9]*)?$' || refuse

if [ "$marks" = false ]; then
	echo "${tag#v}"
	exit 0
fi

# Only the two prerelease forms carry a `-` past the pattern above.
case $tag in
*-*)
	printf 'prerelease=true\nmake_latest=false\n'
	exit 0
	;;
esac

# Assigned on its own so that a git that cannot list stops the script.
tags=$(git tag --list 'v0.1.*')
highest=$(printf '%s\n' "$tags" | sed -En 's/^v0\.1\.(0|[1-9][0-9]*)$/\1/p' | sort -n | tail -n 1)
if [ -n "$highest" ] && [ "$highest" -gt "${tag#v0.1.}" ]; then
	printf 'prerelease=false\nmake_latest=false\n'
else
	printf 'prerelease=false\nmake_latest=true\n'
fi
