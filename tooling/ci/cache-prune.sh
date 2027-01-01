#!/bin/sh
# Leaves one Go, one Cargo and one pnpm cache on dev: the newest of each,
# which is the one a restore by prefix takes (.github/workflows/cache.yml).
# A cache is saved under each new digest of its lockfiles and the old one
# stays, so without this they take the repository's quota and GitHub
# drops what runs still read.
#
# It deletes only keys the setup action restores, and only those `dev`
# saved: a key of another shape, the image layers' among them, stays.
#
# Usage: GITHUB_REPOSITORY=<owner>/<name> tooling/ci/cache-prune.sh,
# with `gh` signed in by a token that may write actions.
set -eu

repo=${GITHUB_REPOSITORY:?cache-prune: GITHUB_REPOSITORY is not set}
list=$(mktemp)
trap 'rm -f "$list"' EXIT INT TERM

# Newest first, so the first of a family is the one kept.
gh api --paginate "repos/$repo/actions/caches?ref=refs/heads/dev&sort=created_at&direction=desc&per_page=100" \
	--jq '.actions_caches[] | "\(.id) \(.size_in_bytes) \(.key)"' >"$list"

kept=' ' deleted=0 bytes=0 read=0
while read -r id size key; do
	read=$((read + 1))
	family=${key%-*}
	digest=${key##*-}
	case $family in
	go | cargo | pnpm) ;;
	*) continue ;;
	esac
	# hashFiles answers 64 hex digits; anything else is another's key.
	test "${#digest}" -eq 64 || continue
	case $digest in *[!0-9a-f]*) continue ;; esac
	case $kept in
	*" $family "*) ;;
	*)
		kept="$kept$family "
		echo "cache-prune: keeping $key"
		continue
		;;
	esac
	echo "cache-prune: deleting $key ($((size / 1048576)) MB)"
	gh api -X DELETE "repos/$repo/actions/caches/$id" </dev/null
	deleted=$((deleted + 1))
	bytes=$((bytes + size))
done <"$list"

echo "cache-prune: read $read caches of dev, deleted $deleted ($((bytes / 1048576)) MB)"
