#!/bin/sh
# Generates the key material the policy service and its callers need and
# puts it in a Secret: the certificate the service serves under, which
# the callers trust as their CA, the key the api and the machine
# listener sign their calls with. The service takes no key from it: it
# fetches the issuer's public keys from the api. All of it is throwaway local material, the counterpart of
# machine-key-material.sh and of policy-tls.sh and policy-keys.sh in
# deploy/local, which make the same pair for the compose stack.
#
# Nothing generated here is written into the repository. The files exist
# in a private temporary directory for as long as `kubectl create` takes
# to read them, and the trap removes them on every exit path.
set -eu

namespace=garam-local
secret=policy-throwaway-key-material
context=${1:?usage: $0 <kubectl context>}
kubectl="kubectl --context $context -n $namespace"

# A Secret that holds the pair is kept whole: a new signing key beside
# the one the api publishes would leave every call refused until the
# api restarted.
if $kubectl get secret "$secret" -o jsonpath='{.data.signing\.pem}' 2>/dev/null | grep -q .; then
  echo "$secret: present, kept"
  exit 0
fi

dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT INT TERM

# The names are the ones the Service answers to inside the cluster. The
# certificate signs itself and is its own root, as in compose.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
  -days 30 -subj "/CN=policy" \
  -addext "subjectAltName=DNS:policy,DNS:policy.garam-local.svc,DNS:policy.garam-local.svc.cluster.local" \
  -addext "basicConstraints=critical,CA:FALSE" \
  -keyout "$dir/tls.key" -out "$dir/tls.crt" 2>/dev/null

openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 \
  -out "$dir/signing.pem" 2>/dev/null

$kubectl create secret generic "$secret" \
  --from-file="$dir/tls.crt" \
  --from-file="$dir/tls.key" \
  --from-file="$dir/signing.pem" \
  --dry-run=client -o yaml | $kubectl apply -f -
echo "$secret: generated 1 certificate and 1 signing key"
