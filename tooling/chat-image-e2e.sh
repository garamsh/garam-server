#!/bin/sh
# Runs the chat's image and checks it: it runs as the server's account,
# starts `garam chat` from its own command, answers both probes, serves
# the page under its content policy, and serves every script and style
# the page names as the bytes the page's integrity value states. The
# subject is the image, which holds a build chat-web's suite never
# serves. Nothing here needs the API: the server reads it on a sign-in.
#
# CHAT_IMAGE names the image, which `make chat-image-e2e` takes from
# image-build unless it is given one.
set -eu

image=${CHAT_IMAGE:?CHAT_IMAGE names the image to check}
server=chat-image-e2e-$$
work=$(mktemp -d)
passed=0

cleanup() {
	docker rm -f "$server" >/dev/null 2>&1 || true
	rm -f "$work/page" "$work/headers" "$work/asset" "$work/tags"
	rmdir "$work" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

fail() {
	echo "chat-image-e2e: $1" >&2
	docker logs "$server" >&2 2>&1 || true
	exit 1
}

user=$(docker image inspect -f '{{.Config.User}}' "$image")
[ "$user" = garam ] || fail "the image runs as '$user', want garam"
passed=$((passed + 1))

docker run -d --name "$server" -p 127.0.0.1::8080 -p 127.0.0.1::9090 \
	-e GARAM_CHAT_ORIGIN=https://chat.invalid \
	-e GARAM_CHAT_API_URL=http://api.invalid \
	-e GARAM_CHAT_SIGN_IN_URL=https://site.invalid/sign-in \
	"$image" >/dev/null
page_at=http://$(docker port "$server" 8080/tcp)
ops_at=http://$(docker port "$server" 9090/tcp)

i=0
until curl -fsS "$ops_at/healthz" >/dev/null 2>&1; do
	[ "$(docker inspect -f '{{.State.Running}}' "$server")" = "true" ] ||
		fail "the container exited before it served /healthz"
	i=$((i + 1))
	[ "$i" -lt 60 ] || fail "/healthz did not answer within 30s"
	sleep 0.5
done
curl -fsS "$ops_at/readyz" >/dev/null || fail "/readyz did not answer ok"
passed=$((passed + 1))

curl -fsS -D "$work/headers" -o "$work/page" "$page_at/" || fail "the page was not served"
grep -qi '^content-security-policy:' "$work/headers" || fail "the page was served under no content policy"
passed=$((passed + 1))

# One line for each tag of the page that names a file of the build.
grep -oE '(href|src)="/assets/[^"]+" integrity="sha384-[^"]+"' "$work/page" >"$work/tags" ||
	fail "the page names no asset with an integrity value: $(cat "$work/page")"
assets=0
while IFS= read -r tag; do
	path=$(printf '%s' "$tag" | cut -d'"' -f2)
	want=$(printf '%s' "$tag" | cut -d'"' -f4)
	curl -fsS -o "$work/asset" "$page_at$path" || fail "$path was not served"
	got=sha384-$(openssl dgst -sha384 -binary "$work/asset" | openssl base64 -A)
	[ "$got" = "$want" ] || fail "$path is $got, and the page states $want"
	assets=$((assets + 1))
done <"$work/tags"
[ "$assets" -eq 2 ] || fail "the page names $assets assets, want a script and a style"
passed=$((passed + 1))

echo "chat-image-e2e: $passed checks passed against $image"
