#!/bin/sh
# Publishes a release's packages to the release storage and rewrites its
# index (ADR-0231). Usage: release-publish.sh <version> <prerelease> <dist-dir>
#
# The storage is S3-compatible and is written with the S3 client on the
# PATH (`aws`), pointed by RELEASES_ENDPOINT at RELEASES_BUCKET, path
# style, under `garam/`. Its key is write-only, so nothing here reads
# through it: what exists is asked of the public address
# RELEASES_PUBLIC. The access key reaches the client through the
# environment the caller gives this one script.
#
# A request through the public edge is capped at 100 MB, so the client
# sends a large file as a multipart upload (its default part is 8 MB;
# nothing here raises it). Nothing is sent until none of the files is
# published yet (a public 404 frees a name; a 200 stops, as does any
# other answer). The index is built from the public one: a 404 is an
# empty list, a 200 that is not an index stops. It is written last, so
# it never names a file the storage lacks.
set -eu

test $# -eq 3 ||
	{
		echo 'release-publish: takes <version> <prerelease> <dist-dir>' >&2; exit 2
	}
version=$1
prerelease=$2
dist=$3
: "${RELEASES_ENDPOINT:?release-publish: RELEASES_ENDPOINT is unset}"
: "${RELEASES_BUCKET:?release-publish: RELEASES_BUCKET is unset}"
: "${RELEASES_PUBLIC:?release-publish: RELEASES_PUBLIC is unset}"
: "${AWS_ACCESS_KEY_ID:?release-publish: the storage key is unset: nothing published}"
: "${AWS_SECRET_ACCESS_KEY:?release-publish: the storage key is unset: nothing published}"

here=$(dirname "$0")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT INT TERM

found=false
for file in "$dist"/*; do
	test -f "$file" && found=true
done
test "$found" = true ||
	{
		echo "release-publish: no file in $dist: nothing published" >&2; exit 1
	}

for file in "$dist"/*; do
	url=$RELEASES_PUBLIC/garam/$version/${file##*/}
	status=$(curl --silent --show-error --head --output /dev/null --write-out '%{http_code}' "$url")
	case $status in
	404) ;;
	200)
		echo "release-publish: $url is already published and is not overwritten: nothing published" >&2
		exit 1
		;;
	*)
		echo "release-publish: asking $url answered $status: nothing published" >&2
		exit 1
		;;
	esac
done

status=$(curl --silent --show-error --output "$work/current.json" --write-out '%{http_code}' "$RELEASES_PUBLIC/garam/index.json")
case $status in
200) node "$here/release-index.mjs" "$version" "$prerelease" "$dist" "$work/current.json" >"$work/index.json" ;;
404) node "$here/release-index.mjs" "$version" "$prerelease" "$dist" >"$work/index.json" ;;
*)
	echo "release-publish: reading index.json answered $status: nothing published" >&2
	exit 1
	;;
esac

# A versioned file never changes, so it is cached for a year; the index
# changes in place, so it is cached for a minute. The storage takes only
# so many requests at once.
aws configure set default.s3.addressing_style path
aws configure set default.s3.max_concurrent_requests 4
export AWS_MAX_ATTEMPTS=10
for file in "$dist"/*; do
	aws --endpoint-url "$RELEASES_ENDPOINT" s3 cp "$file" "s3://$RELEASES_BUCKET/garam/$version/${file##*/}" \
		--cache-control 'public, max-age=31536000, immutable'
done
aws --endpoint-url "$RELEASES_ENDPOINT" s3 cp "$work/index.json" "s3://$RELEASES_BUCKET/garam/index.json" \
	--content-type application/json --cache-control 'public, max-age=60'
