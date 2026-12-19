#!/bin/sh
# Answers one HTTP request on stdin and stdout from the files under /www,
# for `nc -lk -p 8000 -e` in the policy image e2e's static issuer: the
# alpine image carries no httpd. It serves a file by its path and
# nothing else; the request is trusted, as it comes from the one
# container under test on a network of its own.
set -eu
read -r _ path _
while read -r header && [ "$header" != "$(printf '\r')" ]; do :; done
file=/www$path
case $path in
*..*) file= ;;
esac
if [ -n "$file" ] && [ -f "$file" ]; then
	printf 'HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %s\r\nConnection: close\r\n\r\n' "$(wc -c <"$file")"
	cat "$file"
else
	printf 'HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n'
fi
