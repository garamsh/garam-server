#!/bin/sh
# affected prints the modules a change can affect, each with the reason
# it was chosen (ci.md §One entry point per task, #1661): the modules
# whose files the change touches, every module depending on one of
# those, and every module when the change touches a file the root owns
# or one it cannot place. A file under docs/ selects the gate of a
# module that reads it. The modules and the edges no workspace file
# declares are tooling/ci/modules; the rest are read from go.work's
# go.mod files and from pnpm `workspace:` dependencies.
#
# A change to test files alone reaches no dependent, since no other
# module builds them: a unit test selects its module's gate, and a file
# of a suite (<module>/tests/**/*_test.go, <module>/e2e/**) selects its
# module. A `reads` line of the table narrows an edge further. What
# cannot be placed as one of these takes every edge.
#
# pnpm-lock.yaml is a root file, so it selects every module; but no Go
# build reads it, so it runs no suite of a module with a go.mod. Such a
# module's suites run where something else in the change selects it.
# What a module's gate builds from the lockfile, as the platform's
# check-gen does the Yjs bundle, the gate still checks.
#
# Usage: tooling/ci/affected.sh <base>, from the repository root. The
# change is everything between the merge base of <base> and HEAD and the
# working tree, so a local run counts what is not committed yet.
#
# AFFECTED_EVERY, when set, selects every module with it as the reason:
# a push to dev, a run by hand and a promotion into the branch releases
# are cut from check everything.
#
# AFFECTED_FULL, when set, keeps the selection to what the change reaches
# and has its slow checks run with it: the `full-ci` label. A changed
# file that `sensitive` names does the same: it reaches a login, a
# permission, a secret, the removal or move of data, something hard to
# take back once shipped, an isolation boundary or the pipeline itself,
# and such a change passes every check it reaches, the slow ones
# included, before it merges (ci.md §What runs before and after a merge).
# AFFECTED_DEFER, when set, names the modules whose suites are slow: where
# the slow checks do not run, theirs and every suite on this repository's
# images are left out, to run on `dev` after the merge (ci.md §What runs
# before and after a merge).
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
# and `full`, true or false: whether the slow checks run, with which
# ci.yml runs the slow jobs on a pull request too.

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

# The table, comments dropped: one "module dep dep" line each.
lines="$(sed -e 's/#.*//' -e 's/[[:space:]]*$//' "$table" | grep -v '^$' || true)"
rows="$(printf '%s\n' "$lines" | grep -v '^reads ' || true)"
# "module dep path..." of each `reads` line.
reads="$(printf '%s\n' "$lines" | sed -n 's/^reads //p')"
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
for dep in $(printf '%s\n' "$rows" | awk '{for (i = 2; i <= NF; i++) print $i}'); do
	listed "$dep" || fail "$table names $dep as a dependency, and lists no such module"
done

# Every module a workspace file names is in the table.
workspace="$(sed -n 's|^[[:space:]]*\./\([^[:space:])]*\).*|\1|p' go.work 2>/dev/null || true)
$(sed -n 's|^[[:space:]]*-[[:space:]]*\([^[:space:]#]*\).*|\1|p' pnpm-workspace.yaml 2>/dev/null || true)"
for w in $workspace; do
	listed "$w" || fail "$w is a workspace module and $table does not list it"
done

# The edges: the table's, then go.mod requires between Go modules, then
# pnpm workspace: dependencies between packages. One "module dep" line
# each.
edges="$(printf '%s\n' "$rows" | awk '{for (i = 2; i <= NF; i++) print $1, $i}')"
for m in $modules; do
	if test -f "$m/go.mod"; then
		path="$(sed -n 's/^module[[:space:]]*//p' "$m/go.mod")"
		for n in $modules; do
			test "$n" != "$m" && test -f "$n/go.mod" || continue
			if grep -Eq "^([[:space:]]|require[[:space:]]+)$path[[:space:]]+v" "$n/go.mod"; then
				edges="$edges
$n $m"
			fi
		done
	fi
	if test -f "$m/package.json"; then
		name="$(sed -n 's/^  "name": "\(.*\)",$/\1/p' "$m/package.json")"
		for n in $modules; do
			test "$n" != "$m" && test -f "$n/package.json" || continue
			if grep -Fq "\"$name\": \"workspace:" "$n/package.json"; then
				edges="$edges
$n $m"
			fi
		done
	fi
done

# Each `reads` line narrows an edge that exists, and names every path of
# the dependency that the module's files reach for.
while read -r reader dep paths; do
	test -n "$reader" || continue
	printf '%s\n' "$edges" | grep -qxF "$reader $dep" \
		|| fail "$table narrows $reader $dep, which is no edge"
	for named in $(git grep -ohE "(\.\./)+$dep/[A-Za-z0-9_./-]+" -- "$reader" 2>/dev/null | sed 's|^\(\.\./\)*||' | sort -u); do
		covered=''
		for p in $paths; do
			case $p in
			*/) case $named in "$p"*) covered=1 ;; esac ;;
			*) test "$named" = "$p" && covered=1 ;;
			esac
		done
		test -n "$covered" || fail "$reader reads $named, which its 'reads' line in $table does not name"
	done
done <<READS
$reads
READS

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

# The paths whose change runs the slow checks, matched on the lowercased
# path, `*` crossing folders. A doubtful path is in. Documents, tests
# and test data are out: they change nothing that ships, and the ones
# changed run as the fast checks of their part.
sensitive() {
	lower=$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')
	case $lower in
	*.md | docs/* | */docs/*) return 1 ;;
	*_test.go | *-test.sh | *.test.* | testdata/* | */testdata/*) return 1 ;;
	# Screen code guards nothing, save where it draws what came from
	# elsewhere. Keyboard keys are not secrets.
	platform-web/src/components/markdown.tsx | platform-web/src/app/p/*) return 0 ;;
	platform-web/src/*.tsx | platform-web/src/*.css | platform-web/src/*messages.* | platform-web/src/lib/messages/*) return 1 ;;
	site-web/src/*.tsx | site-web/src/*.css | site-web/src/*messages.* | */panel-keys.ts) return 1 ;;
	# The pipeline, the releases and what runs them.
	.github/* | tooling/* | makefile | */makefile | *.mk | go.work | */tooling/*) return 0 ;;
	# Shipped shapes: the APIs, the protocols, stored formats and charts.
	platform/api/* | lib/policy-sdk-go/* | *.proto | *.sql | *schema* | deploy/charts/*) return 0 ;;
	# Data removed or moved.
	*migrat* | *store* | *trash* | *delete* | *remove* | *purge* | *lapsing* | *retention*) return 0 ;;
	# Logins, permissions, secrets and sealing. The policy service decides
	# permissions, all of it.
	policy/* | */org/* | *role* | *registration* | */ca/* | *signer* | *dpop* | *spiffe*) return 0 ;;
	*auth* | *login* | *logout* | *signin* | *signature* | *session* | *account* | *identity*) return 0 ;;
	*token* | *secret* | *credential* | *[/_.-]key[/_.-]* | *[/_.-]keys[/_.-]* | key[/_.-]* | keys[/_.-]* | *keyring* | *keystore* | *keypin* | *keyless* | *keyfile* | *keycalls* | \
	*draftkey* | *appkey* | *orgkey* | *runtimekey* | *apikey* | *privatekey* | *signingkey* | *servicekey* | *operatorkey* | \
	 *crypt* | *seal* | *cert* | *redact*) return 0 ;;
	*permission* | *access* | *approv* | *grant* | *policy* | *rbac* | *invitation*) return 0 ;;
	*/internal/device/*) return 0 ;;
	# Where a token is issued, introspected or accepted and where
	# membership changes, in files the names above do not reach.
	*/issuer.go | */introspect.go | platform/internal/machine/listener.go) return 0 ;;
	platform/internal/api/org*.go | platform/internal/api/every_org.go | platform/internal/api/feed.go | \
	platform/internal/api/password.go | platform/internal/api/device.go) return 0 ;;
	# Isolation.
	*sandbox* | *isolat* | *egress* | *capab* | *dockerfile* | *dockerignore* | */workload/* | */operator/*) return 0 ;;
	esac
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

# Selects the gate of each module whose `reads` line names the path.
select_reading() {
	while read -r reader dep paths; do
		test -n "$reader" || continue
		for p in $paths; do
			case $p in
			*/) case $1 in "$p"*) select_gate "$reader" "reads $1" ;; esac ;;
			*) test "$1" = "$p" && select_gate "$reader" "reads $1" ;;
			esac
		done
	done <<READS
$reads
READS
	return 0
}

# spread holds the modules whose change reaches their dependents, and
# loose those of them with a file that is not Go, which no `reads` line
# narrows.
spread='' loose=''
# locked is set where pnpm-lock.yaml changed, and unlocked then holds
# the modules selected without it.
locked='' unlocked=''

every=${AFFECTED_EVERY:-}
full=${every:-${AFFECTED_FULL:-}}
if test -z "$every"; then
	mergebase="$(git merge-base "$base" HEAD)" || fail "git found no merge base of $base and HEAD"
	files="$(git diff --no-renames --name-only "$mergebase" --)"
	nfiles="$(printf '%s' "$files" | grep -c '' || true)"
	echo "affected: $nfiles files changed since $base (merge base $(printf '%.12s' "$mergebase")), read by git diff against the working tree"
	outside=''
	for f in $files; do
		if test -z "$full" && sensitive "$f"; then full="sensitive path ($f)"; fi
		case $f in
		docs/*) outside="$outside $f"; select_readers "$f"; continue ;;
		pnpm-lock.yaml) locked=1; continue ;;
		esac
		if root_file "$f"; then
			built=1
			for m in $modules; do select_module "$m" "root file $f"; spread="$spread $m" loose="$loose $m"; done
			continue
		fi
		m="$(module_of "$f")"
		if test -z "$m"; then
			built=1
			for m in $modules; do select_module "$m" "$f, which is in no module"; spread="$spread $m" loose="$loose $m"; done
			continue
		fi
		select_reading "$f"
		case $(test_kind "$f" "$m") in
		unit) select_gate "$m" "unit test changed ($f)" ;;
		suite) select_module "$m" "suite file changed ($f)" ;;
		*)
			built=1
			select_module "$m" "changed ($f)"
			spread="$spread $m"
			case $f in *.go) ;; *) loose="$loose $m" ;; esac
			;;
		esac
	done
	test -z "$outside" || echo "affected: in no module or image, so selecting only the gates that read them:$outside"

	# Every module depending on one whose change spreads, until none is
	# added. A narrowed edge is taken for a file that is not Go alone:
	# the paths it names selected the gate above.
	while :; do
		added=''
		for m in $spread; do
			for n in $(printf '%s\n' "$edges" | awk -v m="$m" '$2 == m {print $1}'); do
				case " $spread " in *" $n "*) continue ;; esac
				if printf '%s\n' "$reads" | grep -q "^$n $m "; then
					case " $loose " in *" $m "*) loose="$loose $n" ;; *) continue ;; esac
				fi
				select_module "$n" "depends on $m"
				spread="$spread $n"
				added=1
			done
		done
		test -n "$added" || break
	done

	if test -n "$locked"; then
		built=1
		unlocked="$selected"
		for m in $modules; do select_module "$m" "root file pnpm-lock.yaml"; done
	fi
fi

if test -n "$every"; then
	for m in $modules; do select_module "$m" "$every"; done
	echo "affected: every module — $every"
	locked=''
fi
test -z "$full" || echo "affected: the slow checks run — $full"

# A module selected whole needs no line for its gate.
for m in $modules; do
	is_selected "$m" && gates="$(printf '%s' "$gates" | awk -F "$tab" -v m="$m" '$1 != m')
"
done
n="$(printf '%s\n' "$selected$gates" | grep -c . || true)"
echo "affected: $n of $count modules"
ci='' shared='' suites='' stack_suites='' sharded='' skipped=''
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
		if test -n "${AFFECTED_DEFER:-}" && test -z "$full"; then
			slow=''
			case " $stack " in *' backend-up '*) slow=1 ;; esac
			case " $AFFECTED_DEFER " in *" $m "*) slow=1 ;; esac
			if test -n "$slow"; then
				echo "affected: $target of $m waits for dev"
				continue
			fi
		fi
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
if test -n "$every$built$stack_suites"; then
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
test -n "$images" || echo 'affected: no image is built: none is made from what changed, and no suite runs on one'

if test -n "${AFFECTED_OUTPUT:-}"; then
	whole=false
	test -z "$full" || whole=true
	printf 'ci=[%s]\nsuites=[%s]\nstack-suites=[%s]\nimages=[%s]\nsharded=[%s]\nfull=%s\n' \
		"${ci#,}" "${suites#,}" "${stack_suites#,}" "${images#,}" "${sharded#,}" "$whole" >"$scratch_output"
	cat "$scratch_output" >>"$AFFECTED_OUTPUT"
	echo "affected: written to $AFFECTED_OUTPUT:"
	sed 's/^/  /' "$scratch_output"
fi
