#!/bin/sh
# check-toolchain fails where a version this repository declares and the
# tag of a base image that has to carry it disagree: Dependabot moves the
# FROM line alone (.github/dependabot.yml, #803). The two are compared
# over the components both name. TOOLCHAIN_PAIRS holds
# site,version,dockerfile,image and arrives from tooling/Makefile.
set -eu
fail() { echo "check-toolchain: $*" >&2; exit 1; }
test -n "${TOOLCHAIN_PAIRS:-}" || fail 'TOOLCHAIN_PAIRS names no pair'
for pair in $TOOLCHAIN_PAIRS; do
	IFS=, read -r site declared dockerfile image <<-EOF
	$pair
	EOF
	test -n "$declared" || fail "$site declares no version"
	tags=$(sed -n "s|^FROM[[:space:]]\{1,\}\([^[:space:]]*/\)\{0,1\}$image:\([^@[:space:]-]*\).*|\2|p" "$dockerfile")
	test -n "$tags" || fail "$dockerfile has no tagged FROM line naming $image"
	for tag in $tags; do
		case $tag. in "$declared".*) continue ;; esac
		case $declared. in "$tag".*) continue ;; esac
		fail "$site declares $declared and $dockerfile names $image:$tag"
	done
	echo "check-toolchain: $site $declared agrees with $dockerfile"
done
