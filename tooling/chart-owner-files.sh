#!/bin/sh
# chart-owner-files reads off the render how a Secret's files reach the
# process that reads them as files it owns: the machine listener's key
# material, the policy service's pair, the token signing key of the api
# and the machine listener, the api's Sign in with Apple key and plugin
# registry credential key and Cowork file store credential, the app
# connections' files of the api and the machine listener, and the live channel SVID of both. The
# process refuses a key file it does not own or that any group or other
# bit is set on (ADR-0015), and a refusal of that kind arrives at the
# pod's start, one deploy after a render that looked right.
#
# For each copy it holds: an init container of the copy's name that
# installs the files with the mode the copy is meant to have and sets no
# `runAsUser` of its own, so the file is owned by the pod's account; a
# pod that names a non-root `runAsUser` and an `fsGroup`, which is what
# lets the copy read the 0440 projection; a memory-backed volume of that
# name; and the container that reads it mounting it read-only. The mode
# is what the copy's command installs and the owner is the account the
# copy runs as, which is the pod's runAsUser when the container sets
# none, as the kubelet resolves it. For the signing key and the Apple
# key it also holds that the process reads the path the copy wrote.
#
# The OpenBao identity is a service account token no copy is made of
# (ADR-0379): the kubelet writes it 0600 to the pod's account and opens
# it to the pod's fsGroup for reading, 0640, and the process refuses any
# wider mode. That holds only in a pod that names an fsGroup, so for the
# api in the default render, which logs in, and the machine listener in
# the full one it reads the fsGroup, the audience, the expiry, the
# directory and the path the process reads.
#
# CHART_DIR, CHART_FULL_VALUES, CHART_DEFAULT_VALUES and HELM arrive in
# the environment; deploy/charts/Makefile holds them. The full value
# file is the one that names the signing key's Secret for both
# workloads.

set -e
echo "chart-owner-files: key material, policy pair, signing key, Apple key, registry credential key, Cowork file store credential, app connections, live channel SVID and OpenBao identity, from $CHART_FULL_VALUES and $CHART_DEFAULT_VALUES — mode, owner and directory only, $CHART_DIR/README.md §What the checks are complete over"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
for v in full default; do
	mkdir "$out/$v"
	if [ "$v" = full ]; then values="$CHART_FULL_VALUES"; else values="$CHART_DEFAULT_VALUES"; fi
	$HELM template garam "$CHART_DIR" --values "$values" >"$out/$v/raw"
	awk -v d="$out/$v" '/^---$/ { n++ } { print > (d "/doc" n) }' "$out/$v/raw"
done

checked=0

# deployment <render> <workload>: the file its Deployment is in.
deployment() {
	doc=""
	for f in "$out/$1"/doc*; do
		if grep -q '^kind: Deployment$' "$f" && grep -q "app.kubernetes.io/component: $2\$" "$f"; then doc="$f"; fi
	done
	test -n "$doc" || { echo "chart-owner-files: the $1 render holds no $2 Deployment — the parse is broken"; exit 1; }
}

# copy <workload> <name> <mode> <dir> [<file> [<env>]]: the copy named
# <name> in the <workload> pod, installed <mode> under <dir>; with
# <file> the process also reads <dir>/<file> from <env>, which is
# GARAM_POLICY_SIGNING_KEY_FILE where none is named.
copy() {
	comp="$1"
	name="$2"
	mode="$3"
	dir="$4"
	file="${5:-}"
	env="${6:-GARAM_POLICY_SIGNING_KEY_FILE}"
	deployment full "$comp"
	init="$(awk -v n="$name" '$0 == "        - name: " n { p = 1; print; next } p && /^        - name: / { p = 0 } p { print }' "$doc")"
	test -n "$init" || { echo "chart-owner-files: $comp renders no $name init container"; exit 1; }
	echo "$init" | grep -q "install -m $mode \"[^\"]*/\$f\" \"$dir/\$f\"" \
		|| { echo "chart-owner-files: $comp's $name copy does not install its files $mode under $dir"; exit 1; }
	! echo "$init" | grep -q 'runAsUser' \
		|| { echo "chart-owner-files: $comp's $name copy sets its own runAsUser, so the file is owned by an account the process is not"; exit 1; }
	uid="$(sed -n 's/^        runAsUser: \([0-9]*\)$/\1/p' "$doc")"
	gid="$(sed -n 's/^        fsGroup: \([0-9]*\)$/\1/p' "$doc")"
	test -n "$uid" && test "$uid" != 0 && test -n "$gid" \
		|| { echo "chart-owner-files: $comp's pod names no non-root runAsUser and fsGroup"; exit 1; }
	awk -v n="$name" '$0 == "        - name: " n { p = 1; next } p && /^        - name: / { p = 0 } p { print }' "$doc" | grep -q '^            medium: Memory$' \
		|| { echo "chart-owner-files: $comp's $name volume is not memory-backed"; exit 1; }
	awk '/^          volumeMounts:$/ { p = 1; next } /^[^ ]|^      [a-z]/ { p = 0 } p { print }' "$doc" | grep -A2 "name: $name\$" | grep -q 'readOnly: true' \
		|| { echo "chart-owner-files: $comp's container does not mount $dir read-only"; exit 1; }
	if [ -n "$file" ]; then
		grep -A1 "name: $env\$" "$doc" | grep -q "value: \"$dir/$file\"" \
			|| { echo "chart-owner-files: $comp's process does not read $dir/$file"; exit 1; }
	fi
	echo "chart-owner-files: $comp $name — installed $mode as uid $uid (fsGroup $gid) onto a memory volume, mounted read-only at $dir"
	checked=$((checked + 1))
}

copy machine key-material 0600 /run/garam/key-material
copy policy tls 0600 /run/garam/policy-tls
copy api policy-signing 0400 /run/garam/policy-signing signing.pem
copy machine policy-signing 0400 /run/garam/policy-signing signing.pem
copy api apple-signin 0400 /run/garam/apple-signin AuthKey.p8 APPLE_PRIVATE_KEY_FILE
copy api plugin-registry-key 0400 /run/garam/plugin-registry-key plugin-registry-kek.hex GARAM_PLUGIN_REGISTRY_CREDENTIAL_KEY_FILE
copy api cowork-files 0400 /run/garam/cowork-files secret-key GARAM_COWORK_S3_SECRET_KEY_FILE
copy api connections 0400 /run/garam/connections connection-kek.hex GARAM_CONNECTION_KEY_FILE
copy machine connections 0400 /run/garam/connections connection-kek.hex GARAM_CONNECTION_KEY_FILE
copy api spiffe-svid 0400 /run/garam/spiffe-svid tls.key GARAM_SPIFFE_KEY_FILE
copy machine spiffe-svid 0400 /run/garam/spiffe-svid tls.key GARAM_SPIFFE_KEY_FILE
test "$checked" -eq 11 || { echo "chart-owner-files: $checked copies read, expected 11"; exit 1; }

# identity <render> <workload> <dir>: the service account token the
# <workload> pod logs in to OpenBao with, at <dir>/token.
identity() {
	deployment "$1" "$2"
	gid="$(sed -n 's/^        fsGroup: \([0-9]*\)$/\1/p' "$doc")"
	test -n "$gid" && grep -q "^        runAsGroup: $gid\$" "$doc" \
		|| { echo "chart-owner-files: $2's pod names no fsGroup its containers run in, so its OpenBao identity is written 0644 or to a group they are not in"; exit 1; }
	volume="$(awk '$0 == "        - name: transit-identity" { p = 1; next } p && /^(        - name: |[^ ])/ { p = 0 } p { print }' "$doc")"
	echo "$volume" | grep -q 'audience: "[^"]' && echo "$volume" | grep -qE 'expirationSeconds: [1-9][0-9]*$' \
		&& echo "$volume" | grep -q 'path: token$' \
		|| { echo "chart-owner-files: $2's OpenBao identity is not a token of one audience and an expiry"; exit 1; }
	! echo "$volume" | grep -qi 'mode:' \
		|| { echo "chart-owner-files: $2's OpenBao identity sets a mode of its own"; exit 1; }
	awk '/^          volumeMounts:$/ { p = 1; next } /^[^ ]|^      [a-z]/ { p = 0 } p { print }' "$doc" | grep -A2 'name: transit-identity$' | tr -d '\n' | grep -q "mountPath: $3 .*readOnly: true" \
		|| { echo "chart-owner-files: $2's container does not mount $3 read-only"; exit 1; }
	grep -A1 'name: GARAM_TRANSIT_IDENTITY_FILE$' "$doc" | grep -q "value: \"$3/token\"" \
		|| { echo "chart-owner-files: $2's process does not read $3/token"; exit 1; }
	echo "chart-owner-files: $2 transit-identity — projected for its audience to fsGroup $gid, mounted read-only at $3"
}

identity default api /run/garam/openbao
identity full machine /run/garam/openbao
