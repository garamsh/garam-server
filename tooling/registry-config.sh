#!/bin/sh
# Reads where releases are published, from configuration alone, and
# fails naming whatever is missing. A release workflow runs it before
# any build, so a registry that is not configured costs nothing.
#
# OCI_REGISTRY is the repository variable `host[/prefix]`: a host, with
# a port when it has one, optionally followed by a path every image and
# chart is published under. OCI_REGISTRY_USERNAME, a repository
# variable, and OCI_REGISTRY_PASSWORD, a secret, are what the login
# uses; only their presence is checked here, and neither is printed.
# No address or account is written anywhere else in this repository,
# so moving to another registry changes these three values and nothing
# else.
#
# Appended to $GITHUB_OUTPUT, when set: `registry` (OCI_REGISTRY
# without a trailing slash) and `host` (its first path segment, which
# the login takes). Both are also printed as `registry=...` lines.
set -eu

missing=
for name in OCI_REGISTRY OCI_REGISTRY_USERNAME OCI_REGISTRY_PASSWORD; do
	eval "value=\${$name:-}"
	[ -n "$value" ] || missing="$missing $name"
done
if [ -n "$missing" ]; then
	echo "::error::registry-config: not configured:$missing. OCI_REGISTRY (host or host/prefix) and OCI_REGISTRY_USERNAME are repository variables; OCI_REGISTRY_PASSWORD is a secret of the environment this job runs in. Nothing was built or pushed."
	exit 1
fi

registry=${OCI_REGISTRY%/}
case $registry in
*://* | */ | *' '* | /* | *'@'*)
	echo "registry-config: OCI_REGISTRY must be host or host/prefix, with no scheme, space, credential or trailing slash; read: '$OCI_REGISTRY'" >&2
	exit 1
	;;
esac
host=${registry%%/*}

echo "registry-config: publishing under $registry"
if [ -n "${GITHUB_OUTPUT:-}" ]; then
	printf 'registry=%s\nhost=%s\n' "$registry" "$host" >>"$GITHUB_OUTPUT"
fi
