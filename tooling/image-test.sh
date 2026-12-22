#!/bin/sh
# Builds the test image (ADR-0092) from
# platform/tests/testprincipal/Dockerfile as `<repository>:<commit>`,
# the commit being HEAD's full hash, which the revision label records as
# well. The repository defaults to `garam-test`.
# Nothing is pushed. IMAGE_BUILD_CACHE reads and writes its layers as
# image-build.sh's `--cache` does.
#
# The tag and the label both name HEAD, so a working tree that differs
# from it is refused before anything is built: the image would claim a
# commit whose tree was not what it holds.
set -eu

repository=${1:-garam-test}

refuse() {
	echo "image-test: $1; nothing built" >&2
	exit 1
}

revision=$(git rev-parse --verify HEAD) \
	|| refuse "no commit to tag the image and its revision label with"
status=$(git status --porcelain) \
	|| refuse "git status failed, so whether the working tree matches HEAD ($revision) is unknown"
[ -z "$status" ] \
	|| refuse "the working tree differs from HEAD ($revision), which the tag and the revision label would both name"

image=$repository:$revision
echo "image-test: $image from platform/tests/testprincipal/Dockerfile, context ."
# One linux/amd64 image manifest and no attestation beside it, which
# would make the reference an index.
set --
case ${IMAGE_BUILD_CACHE:-} in
'') ;;
gha) set -- --load --cache-from type=gha,scope=garam-test ;;
gha-write)
	set -- --load --cache-from type=gha,scope=garam-test \
		--cache-to type=gha,mode=max,scope=garam-test
	;;
*) refuse "IMAGE_BUILD_CACHE is $IMAGE_BUILD_CACHE, and gha and gha-write are what it can name" ;;
esac
docker build -t "$image" -f platform/tests/testprincipal/Dockerfile "$@" \
	--platform linux/amd64 --provenance=false --sbom=false \
	--build-arg "IMAGE_REVISION=$revision" .
echo "image-test: built $image $(docker image inspect -f '{{.Id}}' "$image")"
