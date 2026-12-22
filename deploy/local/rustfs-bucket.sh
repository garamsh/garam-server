#!/bin/sh
# Makes the bucket the second argument names in the stack's RustFS where
# it is absent, and writes the store's credential into /credential as
# the two files the api reads, owned by the user the first argument
# gives and readable by that user alone (ADR-0015). Neither is printed.
# The credential is this stack's, from the environment compose gives the
# store and this.
set -eu

owner=${1:?the user that owns the credential files}
bucket=${2:?the bucket to make}

# The signature is made from the credential read on standard input, so
# neither half is in the process list.
signed() {
	printf 'user = "%s:%s"\n' "$RUSTFS_ACCESS_KEY" "$RUSTFS_SECRET_KEY" |
		curl -sS -K - --aws-sigv4 aws:amz:us-east-1:s3 -o /dev/null -w '%{http_code}' "$@"
}

status=$(signed -I "http://rustfs:9000/$bucket")
if [ "$status" = 404 ]; then
	status=$(signed -X PUT "http://rustfs:9000/$bucket")
fi
[ "$status" = 200 ] || { echo "rustfs-bucket: the store answered $status for $bucket" >&2; exit 1; }

umask 077
printf '%s' "$RUSTFS_ACCESS_KEY" >/credential/access-key
printf '%s' "$RUSTFS_SECRET_KEY" >/credential/secret-key
chown "$owner" /credential/access-key /credential/secret-key
