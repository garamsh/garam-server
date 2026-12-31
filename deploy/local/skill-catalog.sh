#!/bin/sh
# Serves this stack's list of public skills over TLS on 8443, as the api
# reads a list from an https address alone. The certificate is made once
# under /tls, for the name its first argument gives, and is what the api
# trusts. The alpine image carries no openssl of its own.
set -eu

name=${1:?the DNS name the certificate holds}

# A mirror that does not answer is asked again.
for wait in 2 5 10 0; do
	apk add --no-cache --quiet openssl && break
	sleep "$wait"
done

[ -e /tls/tls.crt ] || openssl req -x509 -newkey ec \
	-pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj "/CN=$name" \
	-addext "subjectAltName=DNS:$name" \
	-keyout /tls/tls.key -out /tls/tls.crt 2>/dev/null

cd /catalog
exec openssl s_server -quiet -accept 8443 -WWW \
	-cert /tls/tls.crt -key /tls/tls.key
