#!/bin/sh
# Checks what tooling/ci/affected.sh selects, and the reason it prints
# for each module (#1661). Each case commits a change to a scratch
# repository laid out as this one is — two Go modules and a pnpm package,
# two of whose suites a path of the first reaches; a folder no module
# owns — and runs this tree's copy of the script against the commit
# before it, so the tree is clean whatever state this one is in.
#
# Every case reads both what is selected and what is not, so a script
# selecting everything fails here as surely as one selecting nothing.
set -eu

root=$(pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT INT TERM

repo=$scratch/repo
mkdir -p "$repo/tooling/ci" "$repo/lib/tests" "$repo/app" "$repo/web/e2e" "$repo/docs"
cp tooling/ci/affected.sh "$repo/tooling/ci/"
export AFFECTED_OWN_JOB=web
export AFFECTED_IMAGE_GROUP=page
export AFFECTED_JOINED=lib
export AFFECTED_SCREENS=web
cat >"$repo/tooling/ci/modules" <<'TABLE'
# A comment, and a blank line after it.

lib
app lib/
web lib/
tooling
TABLE
printf 'go 1.27\n\nuse (\n\t./app\n\t./lib\n)\n' >"$repo/go.work"
printf 'packages:\n  - web\n' >"$repo/pnpm-workspace.yaml"
printf 'lockfileVersion: 9\n' >"$repo/pnpm-lock.yaml"
printf 'module example.com/lib\n\ngo 1.27\n' >"$repo/lib/go.mod"
printf 'module example.com/app\n\ngo 1.27\n\nrequire example.com/lib v0.0.0\n' >"$repo/app/go.mod"
printf '{\n  "name": "web",\n  "private": true\n}\n' >"$repo/web/package.json"
printf 'ci:\nsuites:\nsuites-parts:\n\t@echo suites db-up\n' >"$repo/lib/Makefile"
printf 'ci:\n' >"$repo/app/Makefile"
printf 'ci:\nshards-check:\nsuites:\nsuites-parts:\n\t@echo part-1of2 db-up backend-up\n\t@echo part-2of2 db-up backend-up\n' >"$repo/web/Makefile"
printf 'ci:\n' >"$repo/tooling/Makefile"
printf 'package lib\n' >"$repo/lib/lib.go"
printf 'package main\n' >"$repo/app/main.go"
printf 'export {};\n' >"$repo/web/index.ts"
printf '# Docs\n' >"$repo/docs/README.md"
for f in lib/lib_test.go lib/tests/store_test.go; do printf 'package lib\n' >"$repo/$f"; done
printf 'export {};\n' >"$repo/web/e2e/page.spec.ts"
printf 'export {};\n' >"$repo/web/index.test.ts"
printf 'IMAGE_CHECK_server := a\nIMAGE_CHECK_page := b\nIMAGE_CHECK_test := c\n' >"$repo/Makefile"

git() { command git -C "$repo" -c user.name=test -c user.email=test@invalid "$@"; }
git init -q
git add -A
git commit -qm base

cases=0
failed=0
fail() {
	echo "affected-test: $1" >&2
	failed=$((failed + 1))
}

# change <path...>: commits a line appended to each path, and runs the
# script against the commit before it, into $out.
out=$scratch/out
change() {
	for p in "$@"; do echo "// changed" >>"$repo/$p"; done
	git add -A
	git commit -qm change
	(cd "$repo" && AFFECTED_OUTPUT="$scratch/github-output" tooling/ci/affected.sh HEAD~1) >"$out" 2>&1 \
		|| { fail "the script failed on a change to $*: $(cat "$out")"; return 0; }
}

# has <line>: the output holds this line, exactly.
has() {
	grep -qxF -- "$1" "$out" || fail "expected the line '$1', got: $(cat "$out")"
}

cases=$((cases + 1))
rm -f "$scratch/github-output"
change app/main.go
has '  app: changed (app/main.go)'
has '  lib: every fast gate runs'
has 'affected: 4 of 4 modules'
has 'affected: images ["server test","page"]'
printf 'ci=["web","lib app tooling"]\nsuites=[]\nstack-suites=[]\nimages=["server test","page"]\nsharded=[]\nfull=false\n' | cmp -s - "$scratch/github-output" \
	|| fail "the output file holds other lines than every gate and every image: $(cat "$scratch/github-output")"

cases=$((cases + 1))
change lib/lib.go
has '  lib: changed (lib/lib.go)'
has '  app: lib/lib.go reaches it'
has '  web: lib/lib.go reaches it'
has 'affected: 4 of 4 modules'
grep -qxF 'ci=["web","lib app tooling"]' "$scratch/github-output" \
	|| fail "web's gate is not a job of its own beside the others': $(cat "$scratch/github-output")"

# A module's suites are a job for each line its suites-parts prints:
# those whose stack runs this repository's images apart from the rest,
# and a module split into shards named.
cases=$((cases + 1))
rm -f "$scratch/github-output"
change web/index.ts
cat >"$scratch/want" <<'WANT'
ci=["web","lib app tooling"]
suites=[]
stack-suites=[{"module":"web","target":"part-1of2","stack":"db-up backend-up"},{"module":"web","target":"part-2of2","stack":"db-up backend-up"}]
images=["server test","page"]
sharded=["web"]
full=false
WANT
cmp -s "$scratch/want" "$scratch/github-output" || fail "web's own selection is wrong: $(cat "$scratch/github-output")"

cases=$((cases + 1))
rm -f "$scratch/github-output"
change lib/lib.go
grep -qxF 'suites=[{"module":"lib","target":"suites","stack":"db-up"}]' "$scratch/github-output" \
	|| fail "lib's suites are not one job on db-up: $(cat "$scratch/github-output")"

# The shared job's gates move into the job of the joined module's suites,
# and stay a job of their own where its suites are not selected.
cases=$((cases + 1))
rm -f "$scratch/github-output"
export AFFECTED_OWN_JOB=lib AFFECTED_JOINED=web
change lib/lib.go
grep -qxF 'ci=["lib"]' "$scratch/github-output" \
	|| fail "the shared gates kept a job of their own: $(cat "$scratch/github-output")"
grep -qF 'stack-suites=[{"gates":"app web tooling","module":"web","target":"part-1of2",' "$scratch/github-output" \
	|| fail "web's first suite job does not run the shared gates: $(cat "$scratch/github-output")"
rm -f "$scratch/github-output"
change app/main.go
grep -qxF 'ci=["lib","app web tooling"]' "$scratch/github-output" \
	|| fail "the shared gates have no job where web's suites are not selected: $(cat "$scratch/github-output")"
export AFFECTED_OWN_JOB=web AFFECTED_JOINED=lib

# Test files reach no other module's suites: a unit test reaches none, a
# suite's file its module's, and neither builds an image that no selected
# suite runs on.
selects() {
	grep -qxF -- "$1" "$scratch/github-output" || fail "expected '$1' in: $(cat "$scratch/github-output")"
}
cases=$((cases + 1))
rm -f "$scratch/github-output"
change lib/lib_test.go
selects 'ci=["web","lib app tooling"]'
selects 'suites=[]'
selects 'images=[]'
rm -f "$scratch/github-output"
change web/index.test.ts
selects 'stack-suites=[]'
selects 'images=[]'

cases=$((cases + 1))
rm -f "$scratch/github-output"
change lib/tests/store_test.go
selects 'suites=[{"module":"lib","target":"suites","stack":"db-up"}]'
selects 'stack-suites=[]'
selects 'images=[]'
rm -f "$scratch/github-output"
change web/e2e/page.spec.ts
selects 'images=["server test","page"]'
grep -q '^stack-suites=\[{"module":"web"' "$scratch/github-output" \
	|| fail "a change to web's browser spec ran no browser suite: $(cat "$scratch/github-output")"

# A line naming a file runs the suites for that file alone, and a path it
# names that is gone fails rather than reaching nothing.
cases=$((cases + 1))
before_named=$(git rev-parse HEAD)
printf 'package lib\n' >"$repo/lib/read.go"
sed -i.bak 's|^web lib/$|web lib/read.go|' "$repo/tooling/ci/modules" && rm "$repo/tooling/ci/modules.bak"
git add -A && git commit -qm 'a line naming a file'
rm -f "$scratch/github-output"
change lib/lib.go
selects 'stack-suites=[]'
rm -f "$scratch/github-output"
change lib/read.go
has '  web: lib/read.go reaches it'
git rm -q lib/read.go && git commit -qm 'the named file gone'
if (cd "$repo" && tooling/ci/affected.sh HEAD) >"$out" 2>&1; then
	fail "a table naming a path that is gone was not refused: $(cat "$out")"
else
	has 'affected: tooling/ci/modules names lib/read.go, which does not exist'
fi
git checkout -q "$before_named" -- tooling/ci/modules
git commit -qm 'the table as it was'

# A file moved from one module to another changes both.
cases=$((cases + 1))
printf 'package lib\n\nconst moved = "far enough to be read as one file renamed"\n' >"$repo/lib/moved.go"
git add -A && git commit -qm 'a file to move'
git mv lib/moved.go app/moved.go
change
has '  lib: changed (lib/moved.go)'
has '  app: changed (app/moved.go)'

# Parts that name nothing would run no suite and read as a pass, and
# one naming no stack would run without what it needs.
cases=$((cases + 1))
cp "$repo/web/Makefile" "$scratch/web.mk"
printf 'ci:\nsuites:\nsuites-parts:\n\t@true\n' >"$repo/web/Makefile"
if (cd "$repo" && tooling/ci/affected.sh HEAD) >"$out" 2>&1; then
	fail "a suites-parts naming no target was not refused: $(cat "$out")"
else
	has 'affected: make -C web suites-parts named no target'
fi
printf 'ci:\nsuites:\nsuites-parts:\n\t@echo part-1\n' >"$repo/web/Makefile"
if (cd "$repo" && tooling/ci/affected.sh HEAD) >"$out" 2>&1; then
	fail "a part naming no stack was not refused: $(cat "$out")"
else
	has 'affected: make -C web suites-parts names no stack for part-1'
fi
cp "$scratch/web.mk" "$repo/web/Makefile"

cases=$((cases + 1))
change go.work
has '  lib: root file go.work'
has '  app: root file go.work'
has '  web: root file go.work'
has '  tooling: root file go.work'
has 'affected: images ["server test","page"]'
has 'affected: 4 of 4 modules'

# The lockfile selects every module and runs no Go module's suites:
# those run where something else in the change selects the module.
cases=$((cases + 1))
rm -f "$scratch/github-output"
change pnpm-lock.yaml
has '  lib: root file pnpm-lock.yaml'
has '  tooling: root file pnpm-lock.yaml'
has 'affected: 4 of 4 modules'
has 'affected: images ["server test","page"]'
has 'affected: no suite of lib: of what changed only pnpm-lock.yaml reaches it, and no Go build reads that'
selects 'suites=[]'
selects 'ci=["web","lib app tooling"]'
selects 'sharded=["web"]'
grep -q '^stack-suites=\[{"module":"web"' "$scratch/github-output" \
	|| fail "the lockfile ran no browser suite: $(cat "$scratch/github-output")"
rm -f "$scratch/github-output"
change pnpm-lock.yaml web/index.ts
selects 'suites=[]'
rm -f "$scratch/github-output"
change pnpm-lock.yaml lib/lib.go
has '  lib: changed (lib/lib.go)'
selects 'suites=[{"module":"lib","target":"suites","stack":"db-up"}]'

cases=$((cases + 1))
change docs/README.md
has 'affected: in no module or image, so read only by the gates naming them: docs/README.md'
has 'affected: 0 of 4 modules'
has 'affected: images []'

# A module with a string naming a folder of docs/ reads what is in it:
# its gate runs, and no suite, image or other module. A comment naming
# one reads nothing.
cases=$((cases + 1))
mkdir -p "$repo/docs/adr"
echo 'const dir = "docs/adr";' >"$repo/web/claims.ts"
echo '// docs/adr says why' >"$repo/lib/doc.go"
git add -A && git commit -qm 'a reader of docs/adr'
rm -f "$scratch/github-output"
change docs/adr/1.md
has '  web: web/claims.ts reads docs/adr'
has 'affected: 1 of 4 modules'
printf 'ci=["web"]\nsuites=[]\nstack-suites=[]\nimages=[]\nsharded=[]\nfull=false\n' | cmp -s - "$scratch/github-output" \
	|| fail "more or less than web's gate reads docs/adr: $(cat "$scratch/github-output")"
rm -f "$scratch/github-output"
change docs/adr/1.md web/index.ts
grep -qF 'sharded=["web"]' "$scratch/github-output" || fail "a document beside web's own file dropped its suites: $(cat "$scratch/github-output")"
has 'affected: 4 of 4 modules'

# A file nothing places can be read by anything.
cases=$((cases + 1))
change NEW
has '  app: NEW, which is in no module'
has 'affected: images ["server test","page"]'
has 'affected: 4 of 4 modules'

# The promotion into the branch releases are cut from: every module,
# whatever changed.
cases=$((cases + 1))
change docs/README.md
rm -f "$scratch/github-output"
(cd "$repo" && AFFECTED_OUTPUT="$scratch/github-output" AFFECTED_EVERY='a promotion into main' tooling/ci/affected.sh HEAD~1) >"$out" 2>&1 \
	|| fail "the script failed on AFFECTED_EVERY: $(cat "$out")"
has '  app: a promotion into main'
has 'affected: every module — a promotion into main'
selects 'full=true'
has 'affected: images ["server test","page"]'
has 'affected: 4 of 4 modules'

# The paths whose change runs the slow checks before the merge, one for each
# pattern line of `sensitive` at least.
for path in .github/workflows/x.yml app/build.mk platform/api/openapi.yaml deploy/charts/a.yaml \
	app/internal/store/a.go app/migrations/1.up policy/crates/a.rs app/internal/org/a.go \
	app/internal/Login/a.go web/src/session.ts app/token.go app/internal/seal/a.go \
	app/internal/permission/a.go web/src/Approve.tsx app/internal/sandbox/a.go \
	app/internal/egress/a.go app/internal/workload/a.go app/internal/device/a.go \
	app/issuer.go app/introspect.go platform/internal/machine/listener.go \
	platform/internal/api/org.go platform/internal/api/password.go; do
	cases=$((cases + 1))
	mkdir -p "$repo/$(dirname "$path")"
	rm -f "$scratch/github-output"
	change "$path"
	has "affected: the slow checks run — sensitive path ($path)"
	selects 'full=true'
done

# Screen code that guards nothing, and keys of a keyboard.
for path in platform-web/src/app/console/login/page.tsx platform-web/src/styles/a.css \
	platform-web/src/lib/messages/store.en.ts site-web/src/features/releases/signing-key.tsx \
	platform-web/src/app/console/_components/panel-keys.ts app/keyboard.go; do
	cases=$((cases + 1))
	mkdir -p "$repo/$(dirname "$path")"
	rm -f "$scratch/github-output"
	change "$path"
	selects 'full=false'
done

# Screen code that draws what came from elsewhere, and keys that are
# secrets.
for path in platform-web/src/components/markdown.tsx 'platform-web/src/app/p/[token]/page.tsx' \
	app/secret_key_ref.go \
	app/internal/keyfile/keyfile.go app/signing_key_store.go; do
	cases=$((cases + 1))
	mkdir -p "$repo/$(dirname "$path")"
	rm -f "$scratch/github-output"
	change "$path"
	selects 'full=true'
done

# A sensitive file and the label run the slow checks of what the change
# reaches, and no other module's suites.
cases=$((cases + 1))
rm -f "$scratch/github-output"
change app/token.go
selects 'suites=[]'
selects 'stack-suites=[]'
cases=$((cases + 1))
rm -f "$scratch/github-output"
change app/main.go
(cd "$repo" && AFFECTED_OUTPUT="$scratch/github-output" AFFECTED_FULL='the full-ci label' tooling/ci/affected.sh HEAD~1) >"$out" 2>&1 \
	|| fail "the script failed on AFFECTED_FULL: $(cat "$out")"
has 'affected: the slow checks run — the full-ci label'
selects 'suites=[]'
selects 'full=true'

# Where CI names slow modules, their suites and every suite on the images
# wait for dev, the gates the joined job would have run keep a job of their
# own, and the whole set leaves nothing out.
cases=$((cases + 1))
rm -f "$scratch/github-output"
export AFFECTED_DEFER=lib AFFECTED_OWN_JOB=lib AFFECTED_JOINED=web
change lib/lib.go
has 'affected: suites of lib waits for dev'
has 'affected: part-1of2 of web waits for dev'
selects 'suites=[]'
selects 'stack-suites=[]'
selects 'sharded=[]'
selects 'ci=["lib","app web tooling"]'
selects 'full=false'
rm -f "$scratch/github-output"
export AFFECTED_DEFER=web
change lib/lib.go
selects 'suites=[{"module":"lib","target":"suites","stack":"db-up"}]'
selects 'stack-suites=[]'
rm -f "$scratch/github-output"
export AFFECTED_DEFER=lib
change app/token.go lib/lib.go
selects 'suites=[{"module":"lib","target":"suites","stack":"db-up"}]'
grep -qF '"target":"part-1of2"' "$scratch/github-output" \
	|| fail "the whole set left a suite on the images out: $(cat "$scratch/github-output")"
unset AFFECTED_DEFER
export AFFECTED_OWN_JOB=web AFFECTED_JOINED=lib

# A change to what a screen is drawn from, its browser suite's files and
# the lockfile among it, keeps that suite before the merge. A slow module
# that draws no screen still waits.
export AFFECTED_DEFER='lib web'
for path in web/index.ts web/e2e/page.spec.ts pnpm-lock.yaml; do
	cases=$((cases + 1))
	rm -f "$scratch/github-output"
	change "$path" lib/lib.go
	has "affected: the browser suites run before the merge — screen changed ($path)"
	has 'affected: suites of lib waits for dev'
	selects 'suites=[]'
	selects 'sharded=["web"]'
	selects 'full=false'
	grep -qF '"target":"part-2of2"' "$scratch/github-output" \
		|| fail "a change to $path left the browser suite to dev: $(cat "$scratch/github-output")"
done

# A document or a unit test of a screen module changes no screen.
for path in web/README.md web/index.test.ts; do
	cases=$((cases + 1))
	rm -f "$scratch/github-output"
	change "$path" lib/lib.go
	selects 'stack-suites=[]'
	grep -q 'screen changed' "$out" && fail "$path was taken for a screen: $(cat "$out")"
done
unset AFFECTED_DEFER

# A document or a test on such a path is one, and an ordinary file runs
# only what it reaches.
cases=$((cases + 1))
mkdir -p "$repo/app/internal/token/testdata" "$repo/docs/login"
rm -f "$scratch/github-output"
change app/internal/token/README.md app/internal/token/a_test.go \
	app/internal/token/testdata/a.json web/src/session.test.ts docs/login/flow.txt app/main.go
grep -q 'the slow checks run' "$out" && fail "an ordinary change ran the slow checks: $(cat "$out")"
selects 'full=false'

# A workspace module the table leaves out fails rather than going
# unselected; the control above is the same tree with it listed.
cases=$((cases + 1))
sed -i.bak '/^app /d' "$repo/tooling/ci/modules" && rm "$repo/tooling/ci/modules.bak"
if (cd "$repo" && tooling/ci/affected.sh HEAD) >"$out" 2>&1; then
	fail "a go.work module missing from the table was not refused: $(cat "$out")"
else
	has 'affected: app is a workspace module and tooling/ci/modules does not list it'
fi

# A module given a job of its own that the table does not list is
# refused, so one renamed there does not join the others unseen.
cases=$((cases + 1))
if (cd "$repo" && AFFECTED_OWN_JOB=gone tooling/ci/affected.sh HEAD) >"$out" 2>&1; then
	fail "an unlisted module was given a job of its own: $(cat "$out")"
fi
has 'affected: AFFECTED_OWN_JOB names gone, and tooling/ci/modules lists no such module'

# An image grouped that the Makefile does not build is refused, so one
# renamed there does not leave its group unseen.
cases=$((cases + 1))
if (cd "$repo" && AFFECTED_IMAGE_GROUP=gone tooling/ci/affected.sh HEAD) >"$out" 2>&1; then
	fail "an unlisted image was grouped: $(cat "$out")"
fi
has 'affected: AFFECTED_IMAGE_GROUP names gone, and the root Makefile has no IMAGE_CHECK_gone'

# A screen module the table does not list is refused, so one renamed
# there does not lose its browser suite before the merge unseen.
cases=$((cases + 1))
if (cd "$repo" && AFFECTED_SCREENS=gone tooling/ci/affected.sh HEAD) >"$out" 2>&1; then
	fail "an unlisted module was taken for a screen: $(cat "$out")"
fi
has 'affected: AFFECTED_SCREENS names gone, and tooling/ci/modules lists no such module'

# A module inside another's folder owns its own files, as platform/yjs
# inside platform: a change there selects it, and the outer module only
# through the path the table gives it.
cases=$((cases + 1))
mkdir -p "$repo/app/bundle"
printf 'build:\n' >"$repo/app/bundle/Makefile"
printf '{\n  "name": "bundle",\n  "private": true\n}\n' >"$repo/app/bundle/package.json"
printf 'packages:\n  - web\n  - app/bundle\n' >"$repo/pnpm-workspace.yaml"
printf 'lib\napp app/bundle/\napp/bundle\nweb lib/\ntooling\n' >"$repo/tooling/ci/modules"
git add -A
git commit -qm 'a nested module'
rm -f "$scratch/github-output"
change app/bundle/package.json
has '  app/bundle: changed (app/bundle/package.json)'
has '  app: app/bundle/package.json reaches it'
grep -q '^  app: changed' "$out" && fail "the nested module's file was counted as app's: $(cat "$out")"

[ "$failed" -eq 0 ] || {
	echo "affected-test: $failed failures over $cases cases" >&2
	exit 1
}
echo "affected-test: $cases cases passed, read against $root/tooling/ci/affected.sh"
