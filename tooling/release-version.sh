#!/bin/sh
# Prints the image version of a release tag, and refuses any tag that
# is not a release (ADR-0432). Its one caller is
# .github/workflows/release.yml, which runs it before anything is built.
#
# A release is `vH.M.L`, a development build of it `vH.M.L-dev.N` and a
# rehearsal candidate `vH.M.L-rc.N`. H, M and L are zero or a positive
# integer and N a positive one, none with a leading zero. The image
# version is the tag without its `v`, so `v0.2.0-dev.2` publishes
# `0.2.0-dev.2`. The repositories are IMMUTABLE, so a tag outside these
# forms is refused here rather than published under a name nothing can
# take back.
#
# With `--marks` it prints instead how the GitHub release is marked, as
# two `name=value` lines the workflow appends to its step outputs: a
# `-dev.N` or `-rc.N` release is a pre-release and not latest, and a
# `vH.M.L` is not a pre-release and is latest unless a higher `vH.M.L`
# is already tagged, the three numbers compared as numbers. It reads the
# tags of the repository it runs in, so the checkout holds them all. The
# one pattern below decides the form and the marks, so the workflow
# holds none.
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
	echo "release-version: tag $tag is not vH.M.L, vH.M.L-dev.N or vH.M.L-rc.N: nothing published (ADR-0432)" >&2
	exit 1
}

# grep reads a value line by line, so a tag holding a newline would
# match on one of its lines.
case $tag in
*'
'*) refuse ;;
esac

number='(0|[1-9][0-9]*)'
release="v$number\.$number\.$number"
printf '%s' "$tag" | grep -Eq "^$release(-(dev|rc)\.[1-9][0-9]*)?\$" || refuse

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
tags=$(git tag --list 'v*')
highest=$(printf '%s\n' "$tags" "$tag" | grep -E "^$release\$" | sed 's/^v//' \
	| sort -t . -k 1,1n -k 2,2n -k 3,3n | tail -n 1)
if [ "v$highest" != "$tag" ]; then
	printf 'prerelease=false\nmake_latest=false\n'
else
	printf 'prerelease=false\nmake_latest=true\n'
fi
