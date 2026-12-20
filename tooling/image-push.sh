#!/bin/sh
# Pushes images a workflow has already built, named
# `<output>=<reference>` on the command line, and records what the
# registry answers with as `<output>-digest` on $GITHUB_OUTPUT
# (ADR-0039: the release records each image's digest beside its tag).
# Its one caller is .github/workflows/release.yml, which says why the
# push is separated from the build.
#
# The push goes through a registry on the runner, IMAGE_PUSH_STAGE
# (host:port, plain HTTP), and regctl copies each image on from there.
# `docker push` cannot publish an attested image here: Docker 28 sends
# the image manifest and then the index to the same tag, and the
# release registry refuses the second as an update of an immutable tag
# (403, v0.1.0-dev.2 and v0.1.0-dev.21). It also sends a layer in one
# request, which the proxy in front of the registry refuses over
# 100 MB. regctl puts every manifest but the index by digest, the index
# alone under the tag, and a blob over 50 MiB in 50 MiB requests; the
# copy is byte for byte, so the digest is the one the stage holds.
#
# Every reference is read out of the local image store before the first
# one is pushed, so a run that built only some of them pushes none. The
# release repositories are IMMUTABLE and half a version cannot be
# re-pushed, so the repair for a partial release is the next version
# rather than this one (ADR-0039 §Consequences).
#
# The digest comes from the registry and not from the build. What a
# consumer resolves is the manifest the registry stores, and a build
# that only loaded locally reported the manifest it made rather than
# the one the push sent: the two agree on an image store that keeps the
# manifest and need not on one that rebuilds it, and this script fixes
# neither store. The read accepts an image manifest and the OCI image
# index an attested build resolves to, whose digest is what signing
# covers: the image and its attestations together. It runs once every
# push has, so a reference that reads back wrong fails the run instead
# of holding back the push after it.
set -eu

test $# -gt 0 \
	|| { echo 'image-push: no image named — a caller passes one <output>=<reference> per image it publishes, and nothing was pushed' >&2; exit 1; }

test -n "${IMAGE_PUSH_STAGE:-}" \
	|| { echo 'image-push: IMAGE_PUSH_STAGE is unset — the images are pushed through that registry, so nothing was pushed' >&2; exit 1; }

test -n "${GITHUB_OUTPUT:-}" \
	|| { echo 'image-push: GITHUB_OUTPUT is unset — the digests are recorded there, so nothing was pushed' >&2; exit 1; }

for pair in "$@"; do
	reference="${pair#*=}"
	test "$reference" != "$pair" && test -n "${pair%%=*}" && test -n "$reference" \
		|| { echo "image-push: $pair is not <output>=<reference>; nothing was pushed" >&2; exit 1; }
	docker image inspect "$reference" >/dev/null \
		|| { echo "image-push: $reference was not built into the local image store; nothing was pushed" >&2; exit 1; }
done

echo "image-push: $# images built, none pushed yet"

regctl registry set "$IMAGE_PUSH_STAGE" --tls disabled
for pair in "$@"; do
	reference="${pair#*=}"
	docker tag "$reference" "$IMAGE_PUSH_STAGE/${reference#*/}"
	docker push "$IMAGE_PUSH_STAGE/${reference#*/}"
done

for pair in "$@"; do
	reference="${pair#*=}"
	regctl registry set "${reference%%/*}" --blob-max 52428800 --blob-chunk 52428800
	regctl image copy "$IMAGE_PUSH_STAGE/${reference#*/}" "$reference"
done

for pair in "$@"; do
	reference="${pair#*=}"
	manifest="$(docker buildx imagetools inspect --format '{{.Manifest.MediaType}} {{.Manifest.Digest}}' "$reference")"
	case "${manifest%% *}" in
	application/vnd.oci.image.manifest.v1+json | application/vnd.docker.distribution.manifest.v2+json | \
		application/vnd.oci.image.index.v1+json) ;;
	*)
		echo "image-push: $reference resolves to ${manifest%% *}, which is neither an image manifest nor an OCI image index" >&2
		exit 1
		;;
	esac
	echo "image-push: pushed $reference, $manifest"
	echo "${pair%%=*}-digest=${manifest##* }" >> "$GITHUB_OUTPUT"
done
