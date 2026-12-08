#!/bin/sh
# bot-boundary holds the module boundary the bot/ tree exists behind
# (ADR-0218): code under bot/ imports nothing of garam outside bot/,
# and code outside bot/ imports of bot/ only its api/ module. The
# daemon's API boundary becomes a module boundary, so garam reaches a
# bot through bot/api alone and bot/ never reaches back into garam.
#
# It reads the quoted import paths out of the tracked Go files, and the
# module paths out of the tracked go.mod files, so it
# runs with no toolchain and no module graph: git names the files, and
# an import string is the token the Go parser reads. A path in a
# comment or a string that is not an import reads as one too, which is
# the safe direction for a boundary check.

set -eu

cd "$(git rev-parse --show-toplevel)"

files="$(git ls-files '*.go')"
mods="$(git ls-files 'go.mod' '*/go.mod')"
bot_files="$(printf '%s\n' "$files" | grep '^bot/' || true)"
outside_files="$(printf '%s\n' "$files" | grep -v '^bot/' || true)"
bot_mods="$(printf '%s\n' "$mods" | grep '^bot/' || true)"
outside_mods="$(printf '%s\n' "$mods" | grep -v '^bot/' || true)"

# import_paths prints each garam import path in the named files' Go
# sources, quoted, deduplicated. A line matches only where the quoted
# path is the line's first token, apart from the `import` keyword and an
# import alias (`_`, `.` or a name), so `import _ "x"` and `import g "x"`
# on one line read as imports and a path in a comment or a string that
# is not an import does not (the boundary test's own list of strings
# among them).
import_paths() {
	printf '%s\n' "$1" \
		| xargs -r grep -hoE '^[[:space:]]*(import[[:space:]]+)?([A-Za-z0-9_.]+[[:space:]]+)?"github\.com/garamsh/garam/[^"]*"' 2>/dev/null \
		| sed -E 's/^[[:space:]]*(import[[:space:]]+)?([A-Za-z0-9_.]+[[:space:]]+)?//' | sort -u || true
}

# mod_paths prints each garam module path the named go.mod files require
# or replace, quoted like import_paths, so one rule reads both. A
# `module` line names the file's own module and is not a dependency, and
# a comment is not read.
mod_paths() {
	printf '%s\n' "$1" \
		| xargs -r sed -E -e 's|//.*||' -e '/^[[:space:]]*module[[:space:]]/d' 2>/dev/null \
		| grep -oE 'github\.com/garamsh/garam[A-Za-z0-9_./-]*' \
		| sed -E 's/^(.*)$/"\1"/' | sort -u || true
}

# A module path boundary, exactly: the path is the module or sits under
# it, so a sibling that merely starts with the same letters (bot/botx,
# bot/apix) is neither.
bot_re='^"github\.com/garamsh/garam/bot(/[^"]*)?"$'
api_re='^"github\.com/garamsh/garam/bot/api(/[^"]*)?"$'

status=0

# Direction 1: bot/ imports and requires no garam package outside bot/.
bad_in="$( { import_paths "$bot_files"; mod_paths "$bot_mods"; } | sort -u | grep -vE "$bot_re" || true)"
if [ -n "$bad_in" ]; then
	echo 'bot-boundary: code under bot/ imports or requires garam outside bot/:' >&2
	printf '%s\n' "$bad_in" >&2
	status=1
fi

# Direction 2: garam outside bot/ imports and requires only bot/api from bot/.
bad_out="$( { import_paths "$outside_files"; mod_paths "$outside_mods"; } | sort -u | grep -E "$bot_re" | grep -vE "$api_re" || true)"
if [ -n "$bad_out" ]; then
	echo 'bot-boundary: garam outside bot/ imports or requires a bot/ package other than bot/api:' >&2
	printf '%s\n' "$bad_out" >&2
	status=1
fi

if [ "$status" -eq 0 ]; then
	printf 'bot-boundary: %s Go files under bot/ and %s outside it import only across bot/api\n' \
		"$(printf '%s\n' "$bot_files" | grep -c '' || true)" \
		"$(printf '%s\n' "$outside_files" | grep -c '' || true)"
fi
exit "$status"
