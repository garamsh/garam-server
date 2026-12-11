#!/bin/sh
# Moves the tag `pinned-<consumer>` to the test image of one commit in
# its repository of the configured OCI registry (ADR-0093), for
# `make test-image-pin`, under the caller's own `docker login`. A
# commit is named by 12 to 40 lowercase hex digits and found under its
# first twelve, the tag tooling/image-test-push.sh pushes it as
# (ADR-0071's default). The tag is made with `docker buildx imagetools
# create`, which stores the same manifest under the new tag, so the
# registry holds the same digest rather than a copy that could name
# another, and the consumer's previous image under that tag loses it in
# the same call.
#
# OCI_REGISTRY (host or host/prefix) names the registry; the repository
# is `$OCI_REGISTRY/garam/test`. Moving the tag depends on the
# registry letting `pinned-*` tags be overwritten while other tags stay
# immutable; without that a consumer's first pin succeeds and every
# later one is refused by the registry, which this script then says.
#
#   tooling/image-test-pin.sh <commit> <consumer>
set -eu

[ $# -eq 2 ] || {
	echo 'usage: tooling/image-test-pin.sh <commit> <consumer>' >&2
	exit 2
}
commit=$1 consumer=$2

# The one repository the test image goes to (ADR-0093). It is held
# here rather than taken as an argument, so no invocation can point the
# image or a pin at another repository; the registry it lives in is the
# configured one.
[ -n "${OCI_REGISTRY:-}" ] || {
	echo 'image-test-pin: OCI_REGISTRY (host or host/prefix) is not set; nothing tagged' >&2
	exit 1
}
registry=${OCI_REGISTRY%/}
repository=$registry/garam/test

refuse() {
	echo "image-test-pin: $1; nothing tagged" >&2
	exit 1
}

printf '%s' "$commit" | grep -Eq '^[0-9a-f]{12,40}$' \
	|| refuse "commit '$commit' is not 12 to 40 lowercase hex digits; the image is pushed under the commit's first twelve"
# A tag is at most 128 characters, and `pinned-` takes 7 of them.
printf '%s' "$consumer" | grep -Eq '^[a-z0-9]([a-z0-9-]{0,119}[a-z0-9])?$' \
	|| refuse "consumer '$consumer' is not lowercase letters, digits and inner hyphens of at most 121 characters"

source=$(printf '%s' "$commit" | cut -c1-12)
pinned=pinned-$consumer

# Answers the digest of the manifest a tag holds, `None` for an absent
# tag, and fails for any other answer.
digest() {
	if answer=$(docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$repository:$1" 2>&1); then
		printf '%s\n' "$answer"
	elif printf '%s' "$answer" | grep -Eqi 'not found|manifest unknown|name unknown|no such manifest|404'; then
		echo None
	else
		return 1
	fi
}

want=$(digest "$source") \
	|| refuse "$repository could not be read; log in to the registry with docker login first"
[ "$want" != None ] \
	|| refuse "$repository holds no image manifest tagged $source; push it first with make test-image-push from that commit"
held=$(digest "$pinned") \
	|| refuse "$repository:$pinned could not be read"
if [ "$held" = "$want" ]; then
	echo "image-test-pin: $repository:$pinned is already $source, $want"
	exit 0
fi
if ! docker buildx imagetools create --tag "$repository:$pinned" "$repository:$source" >/dev/null; then
	[ "$held" = None ] \
		|| refuse "the registry refused moving $pinned from $held to $source; the likely cause is tag immutability without an exception for pinned-* tags"
	refuse "the registry refused tagging $source as $pinned"
fi
got=$(digest "$pinned") \
	|| refuse "$repository:$pinned could not be read back"
[ "$got" = "$want" ] || {
	echo "image-test-pin: $repository:$pinned resolves to $got, not $source's $want" >&2
	exit 1
}
echo "image-test-pin: $repository:$pinned is $source, $want"
