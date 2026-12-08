#!/bin/sh
# bot-boundary holds the module boundary the bot/ tree exists behind
# (ADR-0218): code under bot/ imports nothing of garam outside bot/,
# and code outside bot/ imports of bot/ only its api/ module. The
# daemon's API boundary becomes a module boundary, so garam reaches a
# bot through bot/api alone and bot/ never reaches back into garam.
#
# It reads the quoted import paths out of the tracked Go files, so it
# runs with no toolchain and no module graph: git names the files, and
# an import string is the token the Go parser reads. A path in a
# comment or a string that is not an import reads as one too, which is
# the safe direction for a boundary check.

set -eu

cd "$(git rev-parse --show-toplevel)"

files="$(git ls-files '*.go')"
bot_files="$(printf '%s\n' "$files" | grep '^bot/' || true)"
outside_files="$(printf '%s\n' "$files" | grep -v '^bot/' || true)"

# import_paths prints each garam import path in the named files' Go
# sources, deduplicated. A line matches only where the quoted path is
# the line's first token, apart from an import alias or the `import`
# keyword, so a path in a comment or a string that is not an import
# does not read as one (the boundary test's own list of strings among
# them).
import_paths() {
	printf '%s\n' "$1" \
		| xargs -r grep -hoE '^[[:space:]]*([A-Za-z0-9_.]+[[:space:]]+)?"github\.com/garamsh/garam/[^"]*"' 2>/dev/null \
		| sed -E 's/^[[:space:]]*([A-Za-z0-9_.]+[[:space:]]+)?//' | sort -u || true
}

status=0

# Direction 1: bot/ imports no garam package outside bot/.
bad_in="$(import_paths "$bot_files" | grep -v '^"github\.com/garamsh/garam/bot' || true)"
if [ -n "$bad_in" ]; then
	echo 'bot-boundary: code under bot/ imports garam outside bot/:' >&2
	printf '%s\n' "$bad_in" >&2
	status=1
fi

# Direction 2: garam outside bot/ imports only bot/api from bot/.
bad_out="$(import_paths "$outside_files" | grep '^"github\.com/garamsh/garam/bot' | grep -v '^"github\.com/garamsh/garam/bot/api' || true)"
if [ -n "$bad_out" ]; then
	echo 'bot-boundary: garam outside bot/ imports a bot/ package other than bot/api:' >&2
	printf '%s\n' "$bad_out" >&2
	status=1
fi

if [ "$status" -eq 0 ]; then
	printf 'bot-boundary: %s Go files under bot/ and %s outside it import only across bot/api\n' \
		"$(printf '%s\n' "$bot_files" | grep -c '' || true)" \
		"$(printf '%s\n' "$outside_files" | grep -c '' || true)"
fi
exit "$status"
