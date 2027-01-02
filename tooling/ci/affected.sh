#!/bin/sh
# affected prints what CI runs for a change (ci.md §One entry point per
# task, ADR-0459): the fast gate of every module, and the suites the
# changed paths reach. The modules, and the paths outside its own folder
# that reach a module's suites, are tooling/ci/modules'. A change to
# documents alone runs the gates of the modules that read one of them.
#
# A change to test files alone reaches no other module's suites, since
# none builds them: a unit test reaches none, and a file of a suite
# (<module>/tests/**/*_test.go, <module>/e2e/**) its module's.
#
# pnpm-lock.yaml is a root file, but no Go build reads it, so it runs no
# suite of a module with a go.mod.
#
# Usage: tooling/ci/affected.sh <base>, from the repository root. The
# change is everything between the merge base of <base> and HEAD and the
# working tree, so a local run counts what is not committed yet.
#
# AFFECTED_EVERY, when set, selects every module with it as the reason:
# a run by hand and a promotion into the branch releases are cut from
# check everything.
#
# AFFECTED_QUEUE, when set, does the same for a change to anything
# outside docs/, and leaves a change to documents alone the gates that
# read it: the merge queue's run, and a push to dev no queue read.
#
# AFFECTED_PASSED, when set, selects nothing with it as the reason: a
# push of what the merge queue has passed.
#
# AFFECTED_DEFER, when set, leaves out every suite and every image, the
# slow checks, and names what runs them instead (ci.md §What runs before
# and after a merge). AFFECTED_FULL, when set too, has those the change
# reaches run with it: the `full-ci` label.
#
# The one test run a deferring pull request keeps is a module's rule
# tests: those its `rules-parts` names, where the changed paths reach it.
#
# AFFECTED_OUTPUT, when set, names a file the selection is appended to
# in the form GitHub Actions reads from $GITHUB_OUTPUT, each a JSON list:
#   ci            the jobs that run the selected modules' gates, each the
#                 modules of one job apart by a space
#   suites        {"module", "target", "stack"} for each line a selected
#                 module's `suites-parts` prints: a target of its suites
#                 and the verbs of deploy/local that bring up its stack
#   stack-suites  those of them whose stack runs this repository's
#                 images, which `backend-up` starts; the one of the
#                 module AFFECTED_JOINED names carries the shared job's
#                 modules as "gates" and runs their gates, when both are
#                 selected, and `ci` then holds no shared job
#   images        the jobs that build the images, each the images of one
#                 job apart by a space: every image the root Makefile's
#                 `image-check` takes, unless docs/ and test files alone
#                 changed and no suite on a stack is selected (no image
#                 is built from either: .dockerignore and the two beside
#                 the Dockerfiles leave docs/ out, and `go build` and
#                 `next build` the tests)
#   sharded       the modules whose shards shards-check reads
#   rules         {"module", "target", "stack"} for each line a reached
#                 module's `rules-parts` prints, where the suites wait;
#                 elsewhere the suites run those tests and it is empty
# and `whole`, true or false: whether every module was selected, which
# tooling/ci/passed.mjs reads off the step ci.yml runs for it.

# A module AFFECTED_OWN_JOB names has a job of its own for its gate, and
# the others share one: setting a runner up takes about as long as one
# of their gates, and each job waits for a runner of its own. The images
# AFFECTED_IMAGE_GROUP names are built in one job and the others in a
# second, for the same reason: one job for all of them takes about seven
# minutes, and every suite on a stack waits for it.

# The gates of the shared job run in the job of AFFECTED_JOINED's suites
# where that module is one of them: the two together are shorter than the
# longest job, and take one runner less.

set -eu

# What the repository root owns: a change to any of them can reach every
# module. A path ending in / is a folder.
ROOT_FILES='go.work go.work.sum package.json pnpm-lock.yaml pnpm-workspace.yaml Makefile .gitignore .dockerignore .github/ tooling/'

base=${1:-}
test -n "$base" || { echo 'affected: no base — usage: tooling/ci/affected.sh <base>' >&2; exit 2; }
table=tooling/ci/modules
test -f "$table" || { echo "affected: $table not found — run from the repository root" >&2; exit 2; }

own_job=${AFFECTED_OWN_JOB:-platform policy platform-web}
image_group=${AFFECTED_IMAGE_GROUP:-console site}
joined=${AFFECTED_JOINED:-site-web}
scratch_output=$(mktemp)
trap 'rm -f "$scratch_output"' EXIT INT TERM

fail() { echo "affected: $*" >&2; exit 1; }

all_images="$(sed -n 's/^IMAGE_CHECK_\([a-z]*\) :=.*/\1/p' Makefile)"
test -n "$all_images" || fail "the root Makefile names no IMAGE_CHECK_<image>"

# The table, comments dropped: one "module path ..." line each.
rows="$(sed -e 's/#.*//' -e 's/[[:space:]]*$//' "$table" | grep -v '^$' || true)"
test -n "$rows" || fail "$table lists no module"
modules="$(printf '%s\n' "$rows" | awk '{print $1}')"
count="$(printf '%s\n' "$modules" | wc -l | tr -d ' ')"

for i in $image_group; do
	printf '%s\n' "$all_images" | grep -qxF "$i" \
		|| fail "AFFECTED_IMAGE_GROUP names $i, and the root Makefile has no IMAGE_CHECK_$i"
done

listed() { printf '%s\n' "$modules" | grep -qxF "$1"; }

for m in $modules; do
	test -f "$m/Makefile" || fail "$table lists $m, and $m/Makefile does not exist"
done
for m in $own_job; do
	listed "$m" || fail "AFFECTED_OWN_JOB names $m, and $table lists no such module"
done
listed "$joined" || fail "AFFECTED_JOINED names $joined, and $table lists no such module"
for path in $(printf '%s\n' "$rows" | awk '{for (i = 2; i <= NF; i++) print $i}'); do
	test -e "$path" || fail "$table names $path, which does not exist"
done

# Every module a workspace file names is in the table.
workspace="$(sed -n 's|^[[:space:]]*\./\([^[:space:])]*\).*|\1|p' go.work 2>/dev/null || true)
$(sed -n 's|^[[:space:]]*-[[:space:]]*\([^[:space:]#]*\).*|\1|p' pnpm-workspace.yaml 2>/dev/null || true)"
for w in $workspace; do
	listed "$w" || fail "$w is a workspace module and $table does not list it"
done

if test -n "${AFFECTED_PASSED:-}"; then
	echo "affected: nothing — $AFFECTED_PASSED"
	test -z "${AFFECTED_OUTPUT:-}" \
		|| printf 'ci=[]\nsuites=[]\nstack-suites=[]\nimages=[]\nsharded=[]\nrules=[]\nwhole=false\n' >>"$AFFECTED_OUTPUT"
	exit 0
fi

# The module a path falls in: the longest module folder holding it.
module_of() {
	best=''
	for m in $modules; do
		case $1 in "$m"/*) test "${#m}" -gt "${#best}" && best=$m ;; esac
	done
	printf '%s' "$best"
}

root_file() {
	for r in $ROOT_FILES; do
		case $r in
		*/) case $1 in "$r"*) return 0 ;; esac ;;
		*) test "$1" = "$r" && return 0 ;;
		esac
	done
	return 1
}

# selected holds "module<TAB>reason" lines, in the order chosen.
selected=''
tab="$(printf '\t')"
is_selected() { printf '%s\n' "$selected" | cut -f1 | grep -qxF "$1"; }
# built is set once a file outside docs/ changed.
built=''
# gates holds those of a module selected for its gate alone.
gates=''
select_gate() { printf '%s\n' "$selected$gates" | cut -f1 | grep -qxF "$1" || gates="$gates$1$tab$2
"; }

# The modules a file of docs/ is an input of: those with a string naming
# it or a folder it is in, by its path from the repository root.
select_readers() {
	path=$1
	while test "$path" != docs; do
		for reader in $(git grep -lF -e "\"$path\"" -e "'$path'" -e "\"$path/" -e "'$path/" -- $modules || true); do
			select_gate "$(module_of "$reader")" "$reader reads $path"
		done
		path=${path%/*}
	done
}
select_module() { is_selected "$1" || selected="$selected$1$tab$2
"; }

# The kind of test file a path is: of a unit test, of a suite, or none.
test_kind() {
	case $1 in
	"$2"/e2e/*) echo suite ;;
	"$2"/tests/*_test.go) echo suite ;;
	*_test.go | *.test.ts | *.test.tsx) echo unit ;;
	esac
}

# Selects the suites of every module whose line in the table holds the
# path.
select_reached() {
	while read -r m paths; do
		for p in $paths; do
			case $p in
			*/) case $1 in "$p"*) select_module "$m" "$1 reaches it" ;; esac ;;
			*) test "$1" = "$p" && select_module "$m" "$1 reaches it" ;;
			esac
		done
	done <<ROWS
$rows
ROWS
	return 0
}

# changed is set once a file outside docs/ changed, which runs every
# fast gate. locked is set where pnpm-lock.yaml changed, and unlocked
# then holds the modules selected without it.
changed='' locked='' unlocked=''

every=${AFFECTED_EVERY:-}
defer=${AFFECTED_DEFER:-}
if test -n "$defer" && test -n "${AFFECTED_FULL:-}"; then
	echo "affected: the slow checks run — $AFFECTED_FULL"
	defer=''
fi
if test -z "$every"; then
	mergebase="$(git merge-base "$base" HEAD)" || fail "git found no merge base of $base and HEAD"
	files="$(git diff --no-renames --name-only "$mergebase" --)"
	nfiles="$(printf '%s' "$files" | grep -c '' || true)"
	echo "affected: $nfiles files changed since $base (merge base $(printf '%.12s' "$mergebase")), read by git diff against the working tree"
	outside=''
	for f in $files; do
		case $f in
		docs/*) outside="$outside $f"; select_readers "$f"; continue ;;
		esac
		changed=1
		m="$(module_of "$f")"
		if test -n "$m" && test "$(test_kind "$f" "$m")" = unit; then continue; fi
		test -n "$m" && test "$(test_kind "$f" "$m")" = suite || built=1
		if test "$f" = pnpm-lock.yaml; then
			locked=1
		elif root_file "$f"; then
			for n in $modules; do select_module "$n" "root file $f"; done
		elif test -z "$m"; then
			for n in $modules; do select_module "$n" "$f, which is in no module"; done
		elif test "$(test_kind "$f" "$m")" = suite; then
			select_module "$m" "suite file changed ($f)"
		else
			select_module "$m" "changed ($f)"
			select_reached "$f"
		fi
	done
	test -z "$outside" || echo "affected: in no module or image, so read only by the gates naming them:$outside"

	if test -n "$changed" && test -n "${AFFECTED_QUEUE:-}"; then
		every=$AFFECTED_QUEUE
	elif test -n "$changed"; then
		for m in $modules; do select_gate "$m" 'every fast gate runs'; done
	fi

	if test -n "$locked"; then
		unlocked="$selected"
		for m in $modules; do select_module "$m" "root file pnpm-lock.yaml"; done
	fi
fi

if test -n "$every"; then
	selected='' gates=''
	for m in $modules; do select_module "$m" "$every"; done
	echo "affected: every module — $every"
	locked='' defer=''
fi
test -z "$defer" || echo "affected: every suite and image waits for $defer"

# A module selected whole needs no line for its gate.
for m in $modules; do
	is_selected "$m" && gates="$(printf '%s' "$gates" | awk -F "$tab" -v m="$m" '$1 != m')
"
done
n="$(printf '%s\n' "$selected$gates" | grep -c . || true)"
echo "affected: $n of $count modules"
ci='' shared='' suites='' stack_suites='' sharded='' rules='' skipped=''
for m in $modules; do
	reason="$(printf '%s\n' "$selected$gates" | awk -F "$tab" -v m="$m" '$1 == m {print $2}')"
	if test -z "$reason"; then
		skipped="$skipped $m"
		continue
	fi
	echo "  $m: $reason"
	if grep -q '^ci:' "$m/Makefile"; then
		case " $own_job " in
		*" $m "*) ci="$ci,\"$m\"" ;;
		*) shared="$shared $m" ;;
		esac
	fi
	if test -n "$defer" && is_selected "$m" && grep -q '^rules-parts:' "$m/Makefile" \
		&& ! { test -n "$locked" && test -f "$m/go.mod" \
			&& ! printf '%s\n' "$unlocked" | cut -f1 | grep -qxF "$m"; }; then
		parts="$(make -s --no-print-directory -C "$m" rules-parts)" || fail "make -C $m rules-parts failed"
		test -n "$parts" || fail "make -C $m rules-parts named no target"
		while read -r target stack; do
			test -n "$stack" || fail "make -C $m rules-parts names no stack for $target"
			rules="$rules,{\"module\":\"$m\",\"target\":\"$target\",\"stack\":\"$stack\"}"
		done <<PARTS
$parts
PARTS
	fi
	test -z "$defer" || continue
	is_selected "$m" && grep -q '^suites:' "$m/Makefile" || continue
	if test -n "$locked" && test -f "$m/go.mod" \
		&& ! printf '%s\n' "$unlocked" | cut -f1 | grep -qxF "$m"; then
		echo "affected: no suite of $m: of what changed only pnpm-lock.yaml reaches it, and no Go build reads that"
		continue
	fi
	parts="$(make -s --no-print-directory -C "$m" suites-parts)" || fail "make -C $m suites-parts failed"
	test -n "$parts" || fail "make -C $m suites-parts named no target"
	while read -r target stack; do
		test -n "$stack" || fail "make -C $m suites-parts names no stack for $target"
		job="{\"module\":\"$m\",\"target\":\"$target\",\"stack\":\"$stack\"}"
		case " $stack " in
		*' backend-up '*) stack_suites="$stack_suites,$job" ;;
		*) suites="$suites,$job" ;;
		esac
		case $target in *-[0-9]*of[0-9]*) grep -q '^shards-check:' "$m/Makefile" && case $sharded in *"\"$m\""*) ;; *) sharded="$sharded,\"$m\"" ;; esac ;; esac
	done <<PARTS
$parts
PARTS
done
test -z "$skipped" || echo "affected: skipped, no change reaching them:$skipped"
shared=${shared# }
case " $shared " in
*" $joined "*)
	key="{\"module\":\"$joined\","
	case $stack_suites in
	*"$key"*)
		stack_suites="${stack_suites%%"$key"*}{\"gates\":\"$shared\",\"module\":\"$joined\",${stack_suites#*"$key"}"
		echo "affected: the gates of $shared run in the job of $joined's suites"
		shared=''
		;;
	esac
	;;
esac
test -z "$shared" || ci="$ci,\"$shared\""

images=''
if test -z "$defer" && test -n "$every$built$stack_suites"; then
	grouped='' rest=''
	for image in $all_images; do
		case " $image_group " in
		*" $image "*) grouped="$grouped $image" ;;
		*) rest="$rest $image" ;;
		esac
	done
	test -z "$rest" || images="$images,\"${rest# }\""
	test -z "$grouped" || images="$images,\"${grouped# }\""
fi
echo "affected: images [${images#,}]"
test -n "$images$defer" || echo 'affected: no image is built: none is made from what changed, and no suite runs on one'

if test -n "${AFFECTED_OUTPUT:-}"; then
	whole=false
	test -z "$every" || whole=true
	printf 'ci=[%s]\nsuites=[%s]\nstack-suites=[%s]\nimages=[%s]\nsharded=[%s]\nrules=[%s]\nwhole=%s\n' \
		"${ci#,}" "${suites#,}" "${stack_suites#,}" "${images#,}" "${sharded#,}" "${rules#,}" "$whole" >"$scratch_output"
	cat "$scratch_output" >>"$AFFECTED_OUTPUT"
	echo "affected: written to $AFFECTED_OUTPUT:"
	sed 's/^/  /' "$scratch_output"
fi
