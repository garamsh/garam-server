#!/bin/sh
# Deletes the versions of the layer cache's package that hold no tag.
# Each write moves an image's tag to a new manifest and leaves the one it
# named before behind. The cache is written as one manifest an image
# (image-manifest=true), so an untagged version is no other one's part.
set -eu

versions="orgs/${GITHUB_REPOSITORY_OWNER}/packages/container/${GITHUB_REPOSITORY#*/}%2Flayer-cache/versions"

# Every page is read before anything is deleted, which would shift them.
untagged=$(gh api --paginate "$versions?per_page=100" \
	--jq '.[] | select(.metadata.container.tags | length == 0) | .id')

deleted=0
for id in $untagged; do
	gh api -X DELETE "$versions/$id" >/dev/null
	deleted=$((deleted + 1))
done
echo "layer-cache-prune: deleted $deleted untagged versions"
