#!/bin/sh
# enqueue puts a pull request in its base's merge queue at the commit
# that was reviewed. GitHub refuses it where the head has moved since, or
# where a required check has not passed. `gh pr merge` asks for
# auto-merge instead, which this repository does not allow.
#
# Usage: tooling/ci/enqueue.sh <pull request> <head>, the head by its full
# object name.
set -eu

number=${1:-} head=${2:-}
if test "$#" -ne 2 \
	|| ! printf '%s\n' "$number" | grep -qxE '[1-9][0-9]*' \
	|| ! printf '%s\n' "$head" | grep -qxE '[0-9a-f]{40}'; then
	echo 'enqueue: usage: tooling/ci/enqueue.sh <pull request> <head, all 40 digits>' >&2
	exit 2
fi
id="$(gh api "repos/garamsh/garam-server/pulls/$number" --jq .node_id)"
# The dollar signs are GraphQL's.
# shellcheck disable=SC2016
gh api graphql -f id="$id" -f head="$head" --jq '.data.enqueuePullRequest.mergeQueueEntry | "enqueue: \(.state), position \(.position)"' \
	-f query='mutation($id: ID!, $head: GitObjectID!) {
		enqueuePullRequest(input: {pullRequestId: $id, expectedHeadOid: $head}) {
			mergeQueueEntry { position state }
		}
	}'
