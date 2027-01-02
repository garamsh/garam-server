# Architecture

Current architecture of the system and the decisions behind it. This
file is the index; workers read it before touching code, the PM keeps it
honest.

## Structure

- **Responsibility documents** (one `.md` per domain or concern, e.g.
  `memory.md`, `gateway.md`) — the single source of truth for how the
  system is shaped *now*. To know the current state, read only these:
  what one of them does not hold itself, rule 1 requires it to route to.
- **`adr/`** — the record of individual decisions: direction taken,
  context, rejected alternatives.
- **This file** — the index, and not one of those documents: §Index
  names every file that is one, and the current state stated here is
  this repository's own rather than the system's — where its checks run
  (§Operation) and what its record has no detection for
  (§What nothing detects).

## Rules

1. **Responsibility document skeleton**: current decisions
   (consolidated) / rationale summary with links to the relevant ADRs /
   open questions. Do not copy ADR content — synthesize the present
   state. **Current state a working artifact carries and enforces stays
   in that artifact, and the document that owns the concern routes to
   it** — naming the artifact, the section of it, and what that section
   is authoritative for. That route is what lets §Structure promise the
   current state to a reader of these documents alone: either the state
   is in these documents, or the route to it is. A boundary saying only
   what a document will not restate is not one, because a reader meets
   the refusal and learns neither that the state exists nor where to
   reach it — which is how the chart version rule came to sit in no
   responsibility document at all
   ([ADR-0058](./adr/0058-a-responsibility-document-routes-to-the-artifact-that-enforces-a-rule.md)).
   [web-app.md](./web-app.md) and [api-surface.md](./api-surface.md)
   route that way to `deploy/charts/garam/README.md`, and
   [deployment-contract.md](./deployment-contract.md) §What it is names
   `deploy/charts/garam/README.md` §Pinning a version.
2. **ADRs are append-only.** Once merged, the body is frozen.
   Exceptions: updating the status field (`accepted` → `superseded by
   ADR-XXXX`), fixing typos or broken links, and appending a dated entry
   under `## Errata` when a decision stands but a fact supporting it was
   wrong — the erratum names what falsified the fact, or where the fact
   was wrong when written, what it was wrong about, and the original
   text stays intact. A changed decision means a new ADR that supersedes
   the old one — never an edit.
3. **Decisions land in pairs.** A PR that adds or supersedes an ADR
   must update the affected responsibility documents in the same PR. A
   PR with only one of the two is rejected — the final state lives
   outside the ADR, in the document a reader of the present state
   opens. **Where the decision is a rule of this index, that document
   is this index**
   ([ADR-0062](./adr/0062-an-adr-deciding-a-rule-of-the-index-pairs-with-the-index.md)).
   The rules this index carries are written in it and in no
   responsibility document, so such an ADR affects none and still lands
   its final state in the same PR, in the rule it changes: the pairing
   is performed against the index rather than waived, which is what
   holds this apart from the exemption below. ADR-0060 and ADR-0061
   each landed in rule 4 that way. An ADR whose decision is anything
   else is outside this line and owes the responsibility documents it
   affects.
   **One ADR pairs with nothing: the one that confirms a decision
   already in the record.** It settles which reading of an existing ADR
   was right, leaves that ADR `accepted` with its decision standing
   unqualified, and moves no current state — so nothing a
   responsibility document says becomes wrong or incomplete when it
   merges, and there is no affected document to update. For that ADR
   the final state stays where the confirmed decision already put it,
   which is why this is an exemption from the pairing and not from rule
   1. An author tells the two apart before writing a line, and an ADR
   that supersedes, or that decides anything the record did not already
   hold, is not this case whatever it says about itself.
   [ADR-0057](./adr/0057-a-template-edit-moves-the-chart-version-and-a-reviewer-is-what-checks-it.md)
   is one, confirming
   [ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)'s
   version rule. That rule is carried by
   `deploy/charts/garam/README.md` §Pinning a version and by
   `Chart.yaml`, and
   [deployment-contract.md](./deployment-contract.md) §What it is
   refuses to restate a value the chart carries, so writing it into a
   responsibility document to satisfy the pairing would breach that
   document's own boundary.
   **A pairing that arrives in a later pull request is a breach, and
   the pull request that performs it is where the breach is
   recorded.** By the time anyone can see the pairing did not come,
   the ADR's own pull request is merged and rejecting it reaches
   nothing; the later one is what a reviewer still holds, and it names
   the ADR it is pairing and the commit that added it. That puts both
   ends of the window in the record. Without it a late pairing and a
   performed one are the same diff. It is a breach and not a bound,
   because what decides how long a window stays open follows the ADR's
   merge, so a permission conditioned on the follow-up admits a long
   window on the terms that admit a short one
   ([ADR-0063](./adr/0063-a-late-pairing-is-a-breach-and-the-pull-request-that-performs-it-records-the-window.md)
   records the four late pairings that show it).
4. Keep this index current: every responsibility document and every ADR
   is listed here. `structures/` is not — bootstrap deletes it, and an
   entry for a file that is about to go leaves the index wrong. An ADR
   covers a decision about garam itself — what the system is, how it is
   partitioned, what it serves, and what this repository publishes —
   which is the ground the responsibility documents beside this index
   describe. A rule in `docs/convention/` is not on that ground and
   earns no ADR however much it binds: those files govern how the
   project writes code, tests, commits and documents, whatever system
   they are written for. That line divides which changes this track
   records, not which rule governs where a convention file and a
   structural rule reach one case — rule 8 decides that. A settled
   choice that changes nothing on the ground this track covers does not
   earn one either. A change to `docs/architecture/` itself is on
   neither ground: these rules, and the shape they give the documents
   under them, govern how the record is written rather than what the
   system is. Such a change decides what counts as a defect, and earns
   an ADR, unless both arms hold — no passage that had passed review is
   in violation after it, and the record it writes down was undivided,
   every case in it already sorted the way the change sorts it. Either
   arm alone can be passed by drafting, which is why both are asked
   ([ADR-0060](./adr/0060-a-rule-change-under-docs-architecture-owes-an-adr-unless-the-record-was-undivided.md)).
   #946 rewrote this rule and rule 3, put no passage in violation and
   sorted 40 of 40 the way the history already had, so it earned none.
   #953 put
   [deployment-contract.md](./deployment-contract.md) §What it is in
   violation until the same pull request repaired it, and
   [ADR-0058](./adr/0058-a-responsibility-document-routes-to-the-artifact-that-enforces-a-rule.md)
   was owed. This paragraph earned ADR-0060 on the second arm alone: it
   puts no passage in violation, and #946 and #953 had answered its
   question opposite ways with both merged. Where a rule was first
   decided is no part of this test: what binds a contributor here is
   this project taking a rule in, so an adoption is read by the same two
   arms as any other change — and the ADR one owes records the taking
   in, routing to the template commit rather than restating the rule.
   The test binds only what is written after it
   ([ADR-0061](./adr/0061-adopting-a-rule-the-template-decided-is-a-decision-taken-here.md)
   records the adoptions that divided the record).
5. **Every domain or concern has a responsibility document.** The PR
   that introduces one adds its document; the PR that removes one
   deletes it. A system with no code yet has no more than `structure.md`
   (rule 6), and that is the correct state.
6. **Structural rules live in `structure.md`.** The shape chosen at
   bootstrap imposes rules — what the unit is, what may reference what,
   when a new one is earned — and they belong in the responsibility
   document for that concern, where a reviewer cites one by line and a
   correction is an ordinary edit. Not the ADR: rule 2 freezes that
   body, so superseding the choice of shape would be the price of fixing
   a rule's wording.
7. **A point the structural rules leave to the project is settled in an
   ADR** — the one recording the shape where the question is met at
   bootstrap, a later one where it is met later. Which side is taken
   decides what counts as a defect, so it is a decision under rule 4,
   and the ADR still holds the record after bootstrap. Nothing obliges a
   project to settle a question it has not met: until then the point
   waits under `structure.md`'s open questions, where it binds nothing,
   and moves into that document's current decisions when the project
   takes a side.
8. **Structural rules yield only to what a framework imposes.** Where
   `structure.md` and a convention file decide the same case
   differently, `structure.md` governs, unless the stack-specific file
   that applies decides it as its framework imposes it — the alternative
   fails to build or run, so the project cannot restate it. A stack
   file's spelling of a structural rule is not that: the rule it spells
   is `structure.md`'s. The shape chosen at bootstrap is this project's
   own refinement of what a stack-neutral file states for every project.
   A project with no `structure.md` meets no such conflict, and this
   rule asks nothing of it.
9. **A responsibility document says a mechanism is unbuilt before it
   describes it.** A section describing a mechanism nothing implements,
   or one built in part, opens with that fact; underneath the
   description it reaches a reader who has already believed the
   mechanism is there.
   [adapter.md](./adapter.md) §Readiness and §Subscriptions open that
   way. A document with no `##` heading is one
   section: the fact opens its body, below the line naming what the
   document governs, as [messaging.md](./messaging.md) does. An ADR is
   outside this: a decision is unbuilt when it is taken, and rule 2
   freezes the body afterwards.
10. **An ADR carries the four sections of
    [adr/0000-template.md](./adr/0000-template.md) as `##` headings,**
    spelled as the template spells them: `## Context`, `## Decision`,
    `## Consequences` and `## Signs the decision was wrong`. Further
    sections are allowed. This binds an ADR a pull request adds after
    the rule merged; one merged before it keeps the form it was written
    in, since adding a section is none of rule 2's exceptions
    ([ADR-0110](./adr/0110-a-new-adr-carries-the-four-sections-of-the-adr-template-as-headings.md)).
    A reviewer reads it with
    `rg -c '^## (Context|Decision|Consequences|Signs the decision was wrong)$'`
    on the added file, which gives 4.

## What nothing detects

Rule 1 requires a responsibility document's current decisions to be
consolidated and synthesized. A decision restated at many sites in one
document is neither, and rule 1 has said so since
981c5371a05447f378cf71375ff1e792495afa69, which predates every pull
request named below. Nothing detects a document that has accumulated
those sites, and nothing detects one of them being left behind when the
decision changes. The requirement is stated; the detection is what is
absent.

Rule 3 is not that detection, and it is not what let the sites
accumulate. It pairs an ADR with the responsibility documents it
affects, and its unit is the file: it is satisfied once the affected
document is in the pull request. Of the four cases #558's investigation
read, rule 3 reached one and was breached there: #393 added ADR-0035 and
paired [domains.md](./domains.md) without opening
[overview.md](./overview.md). In the other three it did what it says —
the affected document was opened and moved, or no ADR landed for it to
trigger on. What stayed stale in those three was a further site of a
claim the document was already carrying at several, which is rule 1's
ground and not rule 3's.

An author who has moved one site cannot find the rest by searching for
the decision they just made, and that is a fact about the sites rather
than about the search. The ones left behind are the ones that do not
name the new decision, so the search returns precisely the set that
already moved.
`git show 4b1bef1f31a12bd32f092be355e0165c6e561fb3:docs/architecture/overview.md | grep -oiE '0035|consent'`
returns nothing — 4b1bef1f31a12bd32f092be355e0165c6e561fb3 is the
revision before #556 corrected that document — while
`grep -oE 'ADR-[0-9]{4}'` over the same input returns 76: the search
ran, over a file citing ADRs throughout, and the stale statement of the
cross-organization refusal named neither the number nor the decision's
word.

Searching for the superseded decision instead is a genuine improvement
over searching for the new one, and it is still a search. Two careful
searches of `docs/architecture/overview.md` at
7dd0682f05a449596bcc9fa49363ead04d7a7e81 for the removed
development-only sign-in provider disagreed in opposite directions
inside one count: one missed line 268, which reads `dev-only local`, and
one counted line 106, an §In scope bullet about org structure that may
not carry the claim at all. Between those two searches over that
document the unit being counted was not fixed; that is what the
disagreement shows, and it is not evidence that no unit could be fixed.
What holds either way is rule 1's ground: a document that does not
accumulate the sites has nothing to enumerate.

No pipeline stands behind this either: what `make ci` reads under
`docs/` is what `site-web/src/app/(marketing)/__tests__/claims.test.ts`
reads: the `> Status:` line of each ADR a landing-page claim names, and
whether `docs/architecture/grn-model.md` exists. So no run of it passes
or fails on anything this section describes. What this repository's
workflows do run is §Operation.

[api-surface.md](./api-surface.md) §What nothing checks records the same
shape for a different artifact, the prose inside the two API
specifications. That half is stated there and not here.

## Operation

What this repository runs against itself. `docs/convention/ci.md`
decides how a check is named and secured; this section records where one
runs.

Every job in `ci.yml`, `cache.yml` and `release.yml` runs on
GitHub-hosted `ubuntu-24.04`, and none runs on aurora's runners
([ADR-0112](./adr/0112-promotions-run-on-github-hosted-runners-and-no-ci-job-moves-to-aurora.md)).
A pull request into `dev` is verified by the PM's local run, and a
promotion by those workflows, whose run is its verdict. The exception
in `AGENTS.md` §Roles, "A run that was never dispatched is an absent
check", no longer reaches a promotion. It did while the account's
billing refused hosted minutes, when each job of promotion #1508's
runs 39084547388 and 39084547402 showed `steps=0` with an annotation
naming the account's payments. That ended once the repository went
public on 2026-10-18: attempt 2 of run 39084547402 started its jobs
on hosted runners.

- `.github/workflows/ci.yml` triggers on `pull_request` into `main` or
  `dev`, on `merge_group`, the run of `dev`'s merge queue, on a push to
  `dev` that changes more than `docs/`, and by hand;
  `.github/workflows/cache.yml` on that push alone, and it checks
  nothing; `.github/workflows/docs.yml` on a push to `dev` that changes
  `docs/`; `.github/workflows/release.yml` triggers on a `v*` tag
  (ADR-0039), and publishes no image unless `ci.yml` ran every module on
  the tagged commit and passed it, in `dev`'s merge queue, in a push to
  `dev` or by hand (`tooling/ci/passed.mjs`). No workflow
  publishes the test image; since 2026-12-09 no registry holds it, and
  the Make targets that pushed and pinned it are retired (ADR-0093
  §Errata). `dev` is the default branch, and every pull request but the
  promotion pull request targets it (`docs/convention/git.md`
  §Promotion). The base filter names both `main` and `dev`, so every
  pull request into either starts it (#1657). It named `main` alone from
  #1059 until then, on the owner's decision that verification ran on the
  promotion.
- **A pull request runs every fast gate, the merge queue runs the whole
  set, and one check reports either (#1661).** `ci.yml`'s `changes` job
  runs `make affected` against the pull request's base, which prints each
  module it selects with its reason (`tooling/ci/affected.sh`, over the
  table `tooling/ci/modules`). A change outside `docs/` runs every
  module's gate. It selects a module's suites where a file of the module
  changed, a root file or one in no module changed, or a path the table
  lists beside the module changed
  ([ADR-0459](./adr/0459-every-fast-gate-runs-on-every-pull-request-and-a-change-selects-suites-by-its-paths.md)).
  A file under `docs/` selects only the gate of a module with a string
  naming it or its folder. `pnpm-lock.yaml` selects every module but
  runs no suite of a module with a `go.mod`, since no Go build reads it.
  A unit test file reaches no suite, and a suite's file its own
  module's.
  No image is built where nothing but `docs/` and test files changed and
  no suite on a stack is selected. One `ci (…)` job runs the gate of
  each of platform, policy and platform-web, and one those of the other
  selected modules, which are about as short as a job's setup; and one
  job runs each line the module's `suites-parts` prints: a target of its
  suites and the verbs of `deploy/local` that bring up what it needs.
  Those needing a database alone start at once; those running this
  repository's images wait for the two `image` jobs, which between them
  build each image once in the run, check it and hand it on
  (`STACK_PREBUILT`). Where the site's browser suite and the shared
  gates are both selected, the suite's job runs those gates before the
  suite and no `ci (…)` job is started for them, so their result waits
  for the images. Each checks every one of its images and names those
  that failed (`make images-check`). The platform's `integration` and
  `policy-service` and the console's browser suite run in shards that
  divide their tests by name. The platform's shards take every n-th name
  `go test -list` prints (`platform/Makefile`); for the browser suite
  `ci-ok` fails unless the shards ran every test it declares once
  (`tooling/ci/shards-ran.sh`),
  so a count of shards can change with nothing else to edit. The counts
  are set by the plan's 20 hosted runners at once, which every
  repository of the account shares. `ci-ok` needs all of them and fails
  when one failed, was cancelled, or was skipped while something was
  selected for it. On a pull request every suite and every image waits
  for the merge queue (`AFFECTED_DEFER` in `ci.yml`), whatever the
  change touches, and runs there only with the `full-ci` label, those
  the change reaches. The rule tests do not wait: where a changed path
  reaches a module whose `rules-parts` names a target, a `rules` job
  brings up its database and runs it, the platform's `test-rules` being
  the integration tests `platform/tests/rule-tests.txt` names, which go
  over the whole schema or source tree in seconds and which its suite
  runs too. The queue's run selects every module for a change
  outside `docs/` (`AFFECTED_QUEUE`), on the squashed commit `dev` then
  moves to, so the push that follows looks that pass up and runs nothing
  (`tooling/ci/passed.mjs`). A draft runs
  none of these jobs, `ci-ok` included, and marking it ready for review
  runs the checks on the same head. The gate's name is an expression
  over the event, which a skipped job leaves unevaluated, so no `ci-ok`
  check is on a head before a run has read it. A promotion into `main`
  runs every module, and so do a run by hand and a push to `dev` that no
  queue read. A push to `dev` that changes `docs/` alone runs the gates
  that read what it changed (`docs.yml`) where no queue did. The queue
  is a ruleset on `dev`, the owner's setting, that requires `ci-ok`. The
  split between the runs is
  [ADR-0488](./adr/0488-the-merge-queue-runs-the-whole-set-once-on-the-commit-that-lands.md).
- **A superseded run is cancelled; a release run is not.** `ci.yml`
  declares a concurrency group keyed on
  `github.workflow` and the pull request's number, with
  `cancel-in-progress` there, so a push that replaces a head stops the
  run reading the old one, and so does closing or merging the pull
  request (`ci-closed.yml`), whose run takes no runner. On `dev`, where it is `github.ref`,
  the run in progress finishes.
  `release.yml` declares none, and the absence is what enforces it: a
  group cancels a pending run of that group when a newer one queues
  behind it, whichever way `cancel-in-progress` is set, so a group there
  could leave a release tag publishing nothing at all, and a run
  cancelled mid-publish leaves the version half-published with the next
  version as the only repair (ADR-0039 §Consequences). What reads the
  guard is that `grep -n '^concurrency:' .github/workflows/*.yml` names
  two files, `ci.yml` and `cache.yml`, whose group never cancels a run
  in progress, and not `release.yml` (#899).
- **Every image a release publishes is built before a change lands.**
  `ci.yml`'s `image` jobs build each in the merge queue from what
  `release.yml` says it is built from, and check it, unless `docs/`
  alone changed, which no image is built from. The web one is the image
  a release used to be able to fail on irreversibly: the server
  image was pushed before the web image was built, and immutability
  makes the repair the next version (ADR-0039 §Consequences).
  `release.yml` builds all six and pushes none until all are built
  (#945), so what a build failure there now costs is the run. Until
  #850 no image was built by any check.
- **The checks' image builds take their layers from a cache `dev`
  writes and their bases from `mirror.gcr.io`.**
  The `image` jobs' `make image-check` runs with
  `IMAGE_BUILD_CACHE=read`, on the runner's Docker
  switched to the containerd image store by
  `tooling/enable-containerd-image-store.sh`, and read the layers
  `cache.yml` writes on a push to `dev`, with `write` (#1519). The
  server, policy and test images' are in
  `ghcr.io/garamsh/garam-server/layer-cache`, one tag each, and the
  manifests a write leaves untagged are deleted after it
  (`tooling/ci/layer-cache-prune.sh`). The `images` job of `cache.yml`
  is the one granted `packages: write`, so no pull request changes what
  every run reads. The console and site images' stay in the GitHub
  Actions cache: a Next.js build puts keys it makes in its layers, and a
  package's layers are read by whoever reads the package. GitHub
  restores that cache only from the run's own ref and its base or
  default branch, so the runs on `dev` are its writers too, and each
  write elsewhere took the others' room in the repository's 10 GB
  (garam-server#106).
  `cache.yml` writes the Go, Cargo and pnpm caches the jobs restore as
  well, and leaves the newest of each, the one a restore takes
  (`tooling/ci/cache-prune.sh`). `release.yml`'s tag
  run reads no cache (#1622). The server
  image's `go mod download` is tried three times, 10 and 20 seconds
  apart, so a transient proxy error costs a retry rather than the run
  (#1622).
  A cache does not remove the base's pull: every build reads its base's
  manifest from the registry at `load metadata`, which probe #1521
  measured. The bases come from Google's mirror of Docker's official
  images, by the digests they had on ECR Public. Docker Hub refused
  anonymous pulls past a per-address limit (#1337), and ECR Public caps
  anonymous callers at 500GB of data a month across the addresses
  hosted runners share. Its `429 toomanyrequests: Data limit exceeded`
  failed both attempts of the release run 39120748198 of
  `v0.1.0-dev.4` (then `v0.4.0`) (#1532).
- **The package-install tests pull their base images from
  `mirror.gcr.io` too.** `desktop-package` and `bundle-package` run
  `test-package-arch` and `test-packages` (ADR-0217), installing the
  built packages in unprivileged Arch, Debian and Fedora containers
  whose images — Docker's official `archlinux:base`,
  `debian:trixie-slim` and `fedora:44`, by the digests Docker Hub has —
  are defined once in `tooling/make/test-images.mk` and pulled from
  Google's mirror for the reason above (#1337, #1532).
- **No run here reaches a deployment, so `main` is not what a caller
  meets.** `release.yml` publishes six images on a release tag
  (ADR-0157) and no other workflow pushes one, so a merge to
  `main` publishes nothing; an operator pushes the test image, from a
  checkout, to a repository of the configured OCI registry no deployment pulls (ADR-0092,
  ADR-0093);
  the only cluster a recipe here reaches is the local minikube, and
  what it runs there it built from the working tree (`Makefile`,
  `minikube-images`). What a running garam serves is fixed by the image
  reference its deployment set, and that reference is the deployment's
  record rather than this repository's — for the cluster this project's
  own bots call, it lives in `garamsh/gitops`. Resolving one back to
  a surface is the half this repository holds, and #1020 moved it from
  the tag onto the artifact: `release.yml` passes the commit
  `git rev-parse HEAD` names in the run that built the image, and the
  version of its release tag (ADR-0039, ADR-0157), to each
  Dockerfile, which record the pair as
  `org.opencontainers.image.revision` and `…version` — so
  `docker image inspect -f '{{json .Config.Labels}}'` names the
  commit, and through its `platform/go.mod` the garam version, whose
  `api/openapi.yaml` and `api/machine.yaml` a caller of that deployment
  meets. **A
  label is what the build claimed and not a property of the bytes.**
  Nothing derives it from the layers, so this replaces an unenforced
  step with a readable one rather than removing it: a release tag is
  immutable, which makes its digest a fact the registry
  enforces, and the single link left resting on trust is the git tag
  still naming the commit it named. What the registry held when #1033
  merged, 2026-09-04T16:44Z, was published before the change —
  `0.1.0-dev.1` (then `0.1.0`) carried no labels at all and
  `0.1.0-dev.2` (then `0.2.0`) a pair a person passed by hand — so the
  first image carrying them because these files say so is a
  release after that reading. A development build, which
  `make image-build` produces when given `IMAGE_REGISTRY`, carries the
  same two labels, the version being its tag (ADR-0071), and reaches
  its repository only by a person's push (ADR-0134); without it the
  target tags `:ci` and passes neither
  label a value. A reference this repository did not publish is still
  one only its builder can vouch for, which after the label is a claim
  about where it came from and no longer about what code is in it. An
  answer to "does this route exist" therefore names where it exists, and
  `main` answers a different question than the caller asked (#886).
- **The after-merge run is not taken.** A `push: branches: [main]`
  trigger ran on `ci.yml` until #811. Both triggers read the merge
  result, so what that one alone covered is a `main` that moved between
  the pull request's run and the merge.
- **The merge queue reads that gap.** It runs the whole set on each
  change squashed onto `dev` and everything queued before it, and moves
  `dev` to that commit alone, so a pull request need not be brought up
  to date. A promotion is, by the role that merges it (`AGENTS.md`
  §Roles).
- **Mutation testing runs in no workflow, and that is the decision
  rather than an omission.** `make -C platform mutation` rewrites one
  operator at a time under `platform/internal/` and reports the mutants
  no test noticed. Four full runs on 2026-09-02 each spent around 35
  minutes of CPU on twelve cores and took between 5 minutes 42 seconds
  and 32 minutes of wall time; the spread is the per-mutant timeout,
  accounted for below. A runner with four cores has a third of those and
  slower ones. `platform/internal/` holds 33 of the module's 40 Go
  packages; the seven outside it are `platform/cmd/garam`, the three
  generated from garam's `api/openapi.yaml`,
  `api/machine.yaml` and `platform/proto/`, and `migrations`,
  `platform/tests/e2e` and `platform/tests/integration`, which hold test
  files only (`go list ./... | grep -v /internal/`). So triggering on
  changes under it would exclude a pull request that changes Go outside
  `platform/internal/` as well as the ones that change no Go at all, and
  would still fire on almost every pull request that changes Go and
  roughly double what it costs: of the 120 commits to
  3fbcf9367ad6b66d1ae5e553eb5630471c589036, 47 changed a Go,
  specification or migration file, and 41 of those touch
  `platform/internal/` while six do not. A schedule spends the same
  minutes on a report no pull request is waiting for, and attributes a
  new survivor to no change rather than to the one that raised it. What
  the run buys is an audit of the suite rather than a gate on one
  change, which is why a person invokes it (#875).
  `--timeout-coefficient` is a ratio and not a duration: gremlins allows
  each mutant's `go test` the coverage run's own duration times it, and
  that duration is whatever Go's test cache made it — two runs behind
  #875 measured it at 5.6 seconds and at 0.49 seconds, so the target's
  300 buys half an hour per mutant in the first and two and a half
  minutes in the second. The smaller is enough for every mutant that is
  not a genuine hang. A long budget is paid for only by a mutant that
  hangs, which holds a worker for the whole of it: those two runs spent
  the same 36 minutes of CPU and took 7 and 32 minutes of wall time, and
  the nine mutants that hang in `platform/internal/delivery/gateway.go`
  are the whole difference. gremlins' default of 3 buys a second and a
  half either way, less than compiling one package takes, so every
  mutant times out and gremlins prints `Test efficacy: 0.00%` and exits
  0 having tested nothing — the run `docs/convention/ci.md` §One entry
  point per task says has to be told apart from the one that did the
  work. The target tells them apart by the counts in the report gremlins
  writes rather than in its stream, which says the same on both; the
  report is `json.Marshal` output, so each key is followed directly by
  its value, which is what the target's parse reads. gremlins 0.6.0
  copies the whole module directory into `TMPDIR` once per worker
  (`internal/engine/workdir`), and a worker is a core by default: the Go
  tree is four megabytes and the `platform-web/node_modules` and
  `platform-web/.next` that `make install` and
  `make -C platform-web build` leave behind are another 856, so a run on
  twelve cores after `make ci` writes ten gigabytes — to RAM wherever
  `TMPDIR` is a tmpfs.

## Index

Responsibility documents:

- [structure.md](./structure.md) — the shape garam is partitioned into,
  what may reference what, and when a new boundary is earned
- [overview.md](./overview.md) — what garam is and is not; module list
- [domains.md](./domains.md) — garam's domains named by subject matter,
  and what else under `platform/internal/` is not one
- [organizations.md](./organizations.md) — the tenant hierarchy: the
  top-level tenant, what is grouped inside it, and who belongs to one
- [users.md](./users.md) — human identity
- [sign-in.md](./sign-in.md) — how a person proves who they are, and the
  session that carries the proof afterwards
- [operators.md](./operators.md) — what an organization records about an
  operator and what it authenticates with
- [clusters.md](./clusters.md) — a connected cluster, an instance of
  the connector app whose connector authenticates as it, and the wire
  it speaks
- [bots.md](./bots.md) — the bot domain: the declarations an
  organization places on an instance, what the instance reports back
  and the tokens its connector exchanges for the bots placed on it
- [apps.md](./apps.md) — how every system that connects to garam is
  registered, reviewed, installed in an organization and
  authenticated, and what each app's settings decide; built in part
- [bot-records.md](./bot-records.md) — a bot record an operator
  holds: its assignment, execution, enrollment and tokens, provisioned
  outside garam
- [machine-identity.md](./machine-identity.md) — who is calling on the
  listener a machine identity authenticates on, what a bot
  presents to the browser-facing one, and how a first-party service
  acts in an organization
- [remote-devices.md](./remote-devices.md) — what garam holds of a
  person's own devices and of what they seal for each other
- [messaging.md](./messaging.md) — the durable queue a message reaches
  a bot through, the mark of where its sender stands and
  the public contact that lets one cross an organization boundary, and
  the signature on every message garam hands out
- [agent-email.md](./agent-email.md) — an organization's email domain,
  and how the email of its bots is received, kept, judged and sent;
  the domains built and run by nothing, the rest decided, not built
- [audit.md](./audit.md) — the record garam keeps of what it decided,
  which holds message sends alone
- [grn-model.md](./grn-model.md) — the GRN resource naming model
- [authz.md](./authz.md) — the authorization policy domain: the rules
  that decide what a subject may do, and the engine that decides
- [api-surface.md](./api-surface.md) — the listeners garam serves on,
  what admits a caller to each, and what each one's specification is
  authoritative for
- [adapter.md](./adapter.md) — how garam-server builds the adapter:
  what refuses its start, the defaults it runs on, the tests that hold
  it; garam's `adapter.md` holds the contract it meets
- [cli.md](./cli.md) — the one client CLI, the `garam` binary
  `garam-cli/` builds: how a person signs one in, how a bot runs
  it, what it keeps between runs, and what it calls
- [deployment-contract.md](./deployment-contract.md) — what a deployment
  must plan for that no manifest carries: readiness, termination,
  migration failure, key-material enforcement, and what is not
  established
- [deployment-needs.md](./deployment-needs.md) — what a deployment must
  give each of the six images: settings, files, listeners, probes,
  stop, order of start, what each calls, the public names, what
  codehub must reach, the three databases, and what is not established
- [ai-gateway.md](./ai-gateway.md) — how a bot reaches AI models:
  ai-gateway as an interface deployable at garam or in an
  organization's environment, and garam's gateway, the keys it holds,
  how it routes and what it records; not yet built
- [workspace.md](./workspace.md) — the workspace a bot runs in,
  its WorkspaceClass and BotPool resources, the declaration paths,
  and how a workspace reaches models; not yet built
- [ui-words.md](./ui-words.md) — the words the web applications show
  for what the code calls by other names; built in part
- [web-app.md](./web-app.md) — what the application a person uses garam
  through is responsible for, the one seam it reaches the backend
  through, the design system its pages are built on, and what it does
  not decide
- [desktop-app.md](./desktop-app.md) — the Linux desktop app: its two
  paths to the PC's daemon and to garam's public API, what it must not
  hold, the releases it requires and its packages; the PC's place,
  the account path, the PC's registration and the packages are built
- [desktop-hub.md](./desktop-hub.md) — the desktop app's local hub:
  participants, a bot's creation, chat, mail and the permission check,
  products, connectors, automations, documents and the organizations
  a PC joined; not yet built

ADRs:

- [0001](./adr/0001-grn-segments.md) — GRN segments identify owning
  resources; the five-segment format and the `default` project segment
  are superseded by 0142
- [0002](./adr/0002-iam-style-policy-model.md) — IAM-style policy
  documents, native evaluator
- [0003](./adr/0003-single-cli-topology.md) — single cobra CLI,
  independent api/authz packages
- [0004](./adr/0004-openapi-first-api.md) — OpenAPI spec as source of
  truth
- [0005](./adr/0005-server-side-sessions.md) — server-side sessions
- [0006](./adr/0006-invitation-tokens.md) — invitation tokens
- [0007](./adr/0007-hybrid-statement-collection.md) — hybrid statement
  collection
- [0008](./adr/0008-identity-based-policy-attachments.md) —
  identity-based policy attachments
- [0009](./adr/0009-web-frontend.md) — Next.js web frontend in
  `platform-web/`
- [0010](./adr/0010-dev-auth-provider.md) — development-only sign-in
  provider behind GARAM_DEV_AUTH; superseded by 0044
- [0011](./adr/0011-console-shell.md) — console sidebar shell over org
  sections
- [0012](./adr/0012-agent-operator-model.md) — bots provisioned by
  operators garam never dials
- [0013](./adr/0013-agent-messaging.md) — bot messaging through a
  garam API an adapter polls; its per-organization authority issuing
  the adapter's certificates is superseded by 0100, and its poll interval
  as the delivery latency is amended by 0491
- [0014](./adr/0014-agent-authentication.md) — bots authenticate with
  mTLS on a listener of their own; a bot's revocation by lifetime is
  superseded by 0078, and the client certificate, its authority and
  revocation by lifetime by 0100
- [0015](./adr/0015-operator-identity.md) — operators authenticate as
  bots do; key material travels as files; mTLS for operators, the
  out-of-band first certificate and the shared expiry are superseded by
  0100, and an operator obtaining a bot's certificate by 0118
- [0016](./adr/0016-ca-key-custody.md) — a certificate authority's key
  is sealed by a key the process holds; superseded by 0100 and 0118
- [0017](./adr/0017-machine-process.md) — machine identities are served
  by a process of their own
- [0018](./adr/0018-delivery-acknowledgement.md) — a message is
  completed by the turn-end event that names it; its in-memory pairing
  is superseded by 0079
- [0019](./adr/0019-machine-openapi-spec.md) — the machine listener
  carries an OpenAPI specification of its own; superseded in part by
  0186 for paths under `/cluster-connection/v1alpha1/`
- [0020](./adr/0020-published-artifacts.md) — garam publishes images and
  a contract, not manifests; superseded by 0042
- [0021](./adr/0021-liveness-and-readiness.md) — liveness and readiness
  answer on a port that carries no credential; the port `serve api`'s
  probes answer on is superseded by 0426
- [0022](./adr/0022-watching-an-agent.md) — a bot is watched only
  while someone is watching
- [0023](./adr/0023-web-probes.md) — the web app answers the same two
  probes as the rest
- [0024](./adr/0024-policy-decides-what-an-agent-sends.md) — a policy
  decides what a bot may send; the refusal of another organization's
  recipient before the engine is superseded by 0147
- [0025](./adr/0025-engine-scope-is-a-caller-obligation.md) — an
  unattached policy's org scope is the caller's to hold
- [0026](./adr/0026-the-console-defines-an-agent.md) — the console
  defines a bot and an operator reads that definition; the runtime
  values are superseded by 0077, the define route by 0090, and the
  definition garam holds by 0118
- [0027](./adr/0027-a-watch-crosses-processes-through-postgres.md) — a
  watch crosses between processes through Postgres
- [0028](./adr/0028-oauth-state-is-a-server-side-record.md) — a login's
  state is a server-side record the callback spends
- [0029](./adr/0029-readiness-reports-what-a-replica-cannot-serve-without.md)
  — readiness reports what a replica cannot serve without, so not the
  policy listener
- [0030](./adr/0030-the-login-write-rate-is-bounded-at-the-store.md) —
  the login write rate is bounded at the store
- [0031](./adr/0031-detaching-an-active-policys-last-attachment-is-refused.md)
  — detaching an active policy's last attachment is refused; archiving
  as its remedy is superseded by 0117
- [0032](./adr/0032-garam-ships-the-command-that-mints-an-operators-first-certificate.md)
  — garam ships the command that mints an operator's first certificate;
  superseded by 0100 and 0118
- [0033](./adr/0033-an-operator-claims-the-agent-a-definition-mints.md)
  — an operator claims the bot a definition mints; superseded by
  0077 as the controller's source and as how a managed bot is
  created, by 0100 as what admits it to a certificate route, and by
  0118 in what was left of the definition read and the claim
- [0034](./adr/0034-a-delivered-message-keeps-its-key-and-drops-its-body.md)
  — a delivered message keeps its key and drops its body
- [0035](./adr/0035-a-cross-organization-message-needs-both-organizations-consent.md)
  — a cross-organization message needs both organizations' consent;
  the send-path precondition is superseded by 0147
- [0036](./adr/0036-a-secret-in-garam-is-a-reference-not-a-value.md) — a
  secret in garam is a reference, not a value; narrowed for the
  desktop's environment-variable use by 0227
- [0037](./adr/0037-the-machine-listener-presents-a-per-organization-certificate.md)
  — the machine listener presents a per-organization certificate
  (superseded by 0040)
- [0038](./adr/0038-the-engine-learns-a-subjects-memberships-and-enforces-its-own-scope.md)
  — the engine learns a subject's memberships and enforces its own scope
- [0039](./adr/0039-a-version-tag-publishes-both-images-to-the-accounts-registry.md)
  — a version tag publishes both images to the account's registry;
  superseded in part by 0071, which lets a person push a development
  build, by 0092 for non-release artifacts, whose test-image registry
  and publishing 0093 supersedes in turn, and by 0134 on the repository
  names and on two images being all a release publishes, by 0150 on
  a published web image being bound to one API URL, and by 0157 on a
  release being a `vX.Y.Z` tag until launch
- [0040](./adr/0040-a-pinned-garam-server-certificate-that-rotates-without-a-restart.md)
  — the machine listener presents a pinned garam server certificate, and
  certificates rotate without a restart; its client certificates, the
  issuing authority in the answer and the bot's self-renewal are
  superseded by 0100
- [0041](./adr/0041-a-password-is-garams-own-credential-verified-by-argon2id.md)
  — a password is garam's own credential, verified by Argon2id and
  minted by an invitation; invitation-only registration is superseded
  by 0353, the bound of its verifications by 0415, and the identifier
  made from a username by garam ADR-0421
- [0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)
  — a chart at `deploy/charts/garam/` describes the deployment,
  superseding ADR-0020; its "nothing publishes the chart" and pinning
  by git ref are superseded in part by 0181
- [0043](./adr/0043-a-workloads-account-is-named-by-a-value-and-the-chart-creates-none-by-default.md)
  — a workload's account is named by a value the deployment sets, and
  the chart creates none by default
- [0044](./adr/0044-the-development-only-sign-in-provider-is-removed.md)
  — the development-only sign-in provider is removed, superseding
  ADR-0010
- [0045](./adr/0045-an-organization-registers-an-operator.md) — an
  organization registers an operator, and a definition may name no
  other; that a registration issues no credential is superseded by
  0100, and a definition naming a registered operator by 0118
- [0046](./adr/0046-an-operator-renews-its-certificate-by-presenting-the-one-it-holds.md)
  — an operator renews its certificate by presenting the one it holds,
  and only the newest one renews; superseded by 0100 and 0118
- [0047](./adr/0047-a-domain-reaches-a-sibling-through-its-declared-surface.md)
  — garam is partitioned by domain, and a boundary reaches a sibling
  through the surface that sibling declares
- [0048](./adr/0048-garams-domains-are-named-by-subject-matter.md) —
  garam's domains are named by subject matter, and the Go package list
  is not the domain list
- [0049](./adr/0049-neither-published-specification-promises-anything-across-versions.md)
  — neither published specification promises anything across versions;
  superseded by 0079 for the interservice contracts once a release's
  window is tested
- [0050](./adr/0050-a-specification-states-its-listeners-5xx-once-and-declares-none-per-operation.md)
  — a specification states its listener's 5xx once and declares none per
  operation
- [0051](./adr/0051-an-aggregate-exposes-what-it-persists.md) — an
  aggregate exposes what it persists; its accessor and its answer for
  the three aggregates are superseded by ADR-0069, and its ruling that
  the `policies` field and column stay where they are still stands
- [0052](./adr/0052-a-concern-is-owned-by-the-boundary-whose-subject-matter-it-is.md)
  — a concern is owned by the boundary whose subject matter it is, not
  by the one it was extracted from
- [0053](./adr/0053-an-agent-and-its-operator-report-state-on-the-machine-listener.md)
  — an operator and a bot each report state on the machine listener,
  fenced by the assignment's epoch; the bot route is superseded in
  part by 0078, which fences it by the active generation too
- [0054](./adr/0054-the-concrete-types-rule-binds-every-boundary-not-only-a-domain.md)
  — the concrete-types rule binds every boundary, not only a domain
- [0055](./adr/0055-a-sender-reads-the-state-of-a-message-it-sent.md) —
  a sender reads the state of a message it sent, and garam announces
  nothing
- [0056](./adr/0056-a-published-web-image-is-bound-to-the-release-name-garam-and-make-ci-checks-the-binding.md)
  — a published web image reaches the api Service a release named
  `garam` renders, and `make ci` compares the two; superseded in full
  by 0150
- [0057](./adr/0057-a-template-edit-moves-the-chart-version-and-a-reviewer-is-what-checks-it.md)
  — a template edit that changes the render moves the chart version,
  confirming ADR-0042 rather than superseding it, and review is what
  holds it
- [0058](./adr/0058-a-responsibility-document-routes-to-the-artifact-that-enforces-a-rule.md)
  — a responsibility document routes to the artifact that enforces a
  rule, and a boundary that only refuses is not a route
- [0059](./adr/0059-the-two-specifications-prose-is-not-held-to-agree-and-each-defines-every-member-its-own-caller-meets.md)
  — the two specifications' prose is not held to agree, and each defines
  every member its own caller meets
- [0060](./adr/0060-a-rule-change-under-docs-architecture-owes-an-adr-unless-the-record-was-undivided.md)
  — a change to the rules under `docs/architecture/` earns an ADR unless
  it puts no passage in violation and the record it writes down was
  undivided
- [0061](./adr/0061-adopting-a-rule-the-template-decided-is-a-decision-taken-here.md)
  — adopting a rule the conventions template decided is a decision taken
  here, and the ADR records the adoption
- [0062](./adr/0062-an-adr-deciding-a-rule-of-the-index-pairs-with-the-index.md)
  — an ADR whose decision is a rule of this index pairs with the index,
  not with a responsibility document
- [0063](./adr/0063-a-late-pairing-is-a-breach-and-the-pull-request-that-performs-it-records-the-window.md)
  — a pairing that arrives in a later pull request is a breach,
  recorded on the pull request that performs it
- [0064](./adr/0064-an-operator-enrols-with-a-one-time-token-and-keeps-its-key-in-its-own-cluster.md)
  — an operator enrols with a one-time token, generates its own key pair
  in its own cluster, and garam signs a key it never holds; the token,
  the request, the route and the handshake identity are superseded by
  0100; what 0100 left of it is superseded by 0117
- [0065](./adr/0065-garam-states-what-deleting-an-organization-destroys-before-the-act.md)
  — garam answers what deleting an organization would destroy before
  the act, counting on the server and naming the certificate authority
  separately as the one thing that cannot be made again
- [0066](./adr/0066-no-aggregate-gains-an-exported-restore-path-to-satisfy-a-layout-rule.md)
  — no aggregate gains an exported restore path in order to satisfy a
  layout rule, so a domain's store stays beside its aggregate and
  ADR-0051's reserved question is answered on its own evidence or not
  at all; superseded by ADR-0069, which answered it on that evidence
- [0067](./adr/0067-a-member-mints-a-second-enrollment-token-where-the-operator-holds-no-certificate.md)
  — a member mints an operator another enrollment token where it holds
  no certificate, superseding ADR-0064's open item, and the refusal
  where it holds one is where that question stays open; superseded by
  0100, which answers it
- [0069](./adr/0069-the-aggregates-are-data-carriers-so-the-driver-leaves-the-domain-package.md)
  — the aggregates are data carriers, so the driver leaves the domain
  package: no method on one assigns a field, so the fields are exported,
  the accessors go, and the store moves to
  `platform/internal/<domain>/postgres/` named for the technology it
  implements against. Supersedes ADR-0066 whole and ADR-0051 in part;
  `platform/internal/user` is the pilot and the other nine domains
  follow in their own pull requests
- [0070](./adr/0070-an-organization-deletes-an-operator-and-the-record-it-withdraws-is-what-that-operator-authenticated-on.md)
  — an organization deletes an operator, and the record it withdraws is
  what that operator authenticated on: the machine listener reads the
  registration per connection through a seam of the trust root's shape,
  so deleting stops the operator with no revocation list, no responder
  and no stored serial. Supersedes ADR-0045's refusal of a delete route
  and, for an operator alone, ADR-0014's "revocation is by lifetime";
  a bot is answered without a read and its certificate is untouched;
  its per-connection read is superseded by 0100's per-request one, and
  the refusal while a definition names the operator by 0118
- [0071](./adr/0071-a-development-image-shares-the-release-repository-and-its-tag-says-it-is-not-a-release.md)
  — a development image shares the release repository, and its tag says
  it is not a release: one repository per image, a bare `X.Y.Z` for a
  release alone, a commit-derived or prerelease tag for a development
  build `make image-build` produces locally and pushes nowhere.
  Supersedes ADR-0039's "the only trigger that publishes" in part; its
  one repository per image was superseded by 0095 and is restored by
  0134, and its bare `X.Y.Z` for a release is superseded in part by
  0157
- [0072](./adr/0072-the-console-presents-a-group-as-a-team-with-a-page-of-its-own.md)
  — the console presents a group as a team with a page of its own:
  Teams and People replace Groups and Members in the console, a team
  list opens a page per team for its membership and settings, and the
  group's API, identity and authorization are unchanged
- [0073](./adr/0073-the-console-manages-policies-and-their-attachments-under-permissions.md)
  — the console manages policies and their attachments under
  Permissions: a Policies and an Attachments view over the existing
  policy operations, any stored version made the default, a stated and
  confirmed scope before a policy evaluates, and a subject's policies
  sorted by source with what was not read marked unchecked; its archive
  and "no delete" are superseded by 0117, and the console no longer
  manages attachments or creates old-engine documents (0169, #1975)
- [0074](./adr/0074-an-operator-carries-a-name-and-description-and-the-console-gives-it-a-page-of-its-own.md)
  — an operator carries a name and description beside its GRN, changed
  on `iam:operator.update` and moving nothing it authenticates or enrols
  by; the console lists operators by name and opens a page per
  operator, with the identifier wherever a name alone could be
  ambiguous
- [0075](./adr/0075-an-agent-is-started-from-a-template-copied-once-and-carries-a-name-of-its-own.md)
  — a bot is started from a template copied once and carries a name
  of its own: templates are an organization's resource on
  `iam:bot-template.*` actions with nothing linking them to the bots
  defined from them, a definition's name changes on `iam:bot.rename`
  and moves nothing else, and the console lists desired bots by name
  apart from what operators report. Which service owns a template is
  superseded by 0077, its template writes and forms by 0088, and
  copying values into a new definition by 0090; the read of garam's own
  templates is superseded by 0117, and the bot's own name and its
  rename by 0118
- [0077](./adr/0077-execution-definitions-move-to-the-operator-control-service-and-each-agent-cuts-over-alone.md)
  — execution definitions and templates move to a separately deployed
  Operator control service with its own store, garam keeps identity,
  names, assignment and collaboration, and existing bots cut over one
  GRN at a time with one active source and no new workload or volume;
  garam's managed creation is built, and the rest is unbuilt. Its
  cutover of templates is superseded by 0088; each legacy bot cutting
  over alone is superseded by 0117
- [0078](./adr/0078-a-lifecycle-authority-activates-a-runtime-generation-and-old-generations-and-lineages-are-fenced.md)
  — a lifecycle authority activates a runtime generation distinct from
  the GRN, epoch and revision; old generations and replaced credential
  lineages are refused per request, applied configuration is the
  runtime's report, and execution authority is a scoped expiring
  delegation plus a high-trust permission; garam's generation fence and
  recovery are built, and the shipped adapter does not use them yet; a
  lineage of certificates is superseded by 0100's lineage of tokens
- [0079](./adr/0079-interservice-contracts-keep-adjacent-releases-compatible-and-replay-by-stable-identifier.md)
  — interservice contracts keep adjacent releases compatible in both
  upgrade orders and refuse what they do not support, a message replays
  by a stable identifier and a reply leaves through a durable outbox,
  and no effect is exactly-once; unbuilt
- [0080](./adr/0080-an-agents-execution-row-is-the-one-lock-its-writes-and-replacements-share.md)
  — every bot has one execution row, the lock its protected writes
  and its replacements share: other domains take it through the
  declared `bot_execution_admit` function in their own transaction,
  each reading its answer into its own input and refusal, and a
  replacement takes it exclusively, so no write of a replaced
  generation commits after its replacement; its legacy mode is
  superseded by 0117
- [0081](./adr/0081-a-test-only-command-signs-in-the-first-principal-of-a-database-it-creates.md)
  — a test-only command under `platform/tests/testprincipal` creates a
  fresh local database and signs in its first principal under a
  versioned contract; no Garam binary carries it, and everything after
  that principal goes through public routes. Superseded in part by 0092,
  whose test image carries it
- [0082](./adr/0082-a-standalone-host-runs-its-agent-under-a-supervisor-an-administrator-approves-by-its-keys.md)
  — a standalone host's lifecycle authority is a supervisor garam
  registers for one bot on an administrator's approval of the host's
  own keys; it activates that bot on the execution routes, renews
  its own certificate, and is replaced or revoked only by an
  administrator; the host's runner is 0085's; its key pairs, spending
  by certificate requests and certificate renewal are superseded by
  0100; the browser's legacy `operatorGrn` is superseded by 0117; the
  host's preparing and running under garam's runner is superseded by
  0328, and the approval, spending and credential stand
- [0083](./adr/0083-a-durable-reply-is-admitted-under-a-fixed-budget-from-its-creation-and-its-key-is-answered-after-it.md)
  — `POST /outbox-messages` under `durable-delivery.v1` stores a
  durable reply only while its creation instant is inside a fixed
  seven-day budget, judged on the database's clock when the insert
  runs, and answers a key that already stores a message after the
  budget too
- [0084](./adr/0084-the-adapter-activates-its-generation-and-reports-runtime-status-under-a-contract-garam-owns.md)
  — the adapter activates the generation its runtime reports and
  reports that runtime's status under `agent-execution.v1`, a contract
  garam owns and the lifecycle authority serves: an adapter-derived
  request identifier, a verified binding, the highest token version,
  and no protected call before activation or after a definite refusal;
  the adapter's half is built, the standalone supervisor that served it
  (0085) is removed by 0328, and the Operator control service does not
  yet; its mTLS
  transport and `Garam-Placement` in `Authorization` are superseded by
  0100; the adapter's legacy mode is superseded by 0117
- [0085](./adr/0085-a-standalone-supervisor-owns-each-generation-as-three-containers-on-a-rootless-docker-daemon.md)
  — a standalone supervisor, a foreground host process holding the
  Docker socket alone, owns each generation as a runtime, a workspace
  and an adapter container in one network namespace over two volumes
  it created and recognises by a nonce; it adopts by a recorded name
  and nonce, drains with SIGTERM and no deadline until both writers
  exit, and serves the adapter's activation over TLS on a socket only
  that generation mounts; the adapter's certificate there is superseded
  by 0100; superseded by 0328
- [0086](./adr/0086-a-legacy-agent-cuts-over-through-stages-garam-records-under-its-execution-lock.md)
  — a legacy bot moves its source to the Operator under its GRN
  through `agent-cutover.v1`: garam freezes the source against the
  import's digest and records the switch under the bot's execution
  lock, holds the bot's first activation and its operator's
  certificate route on that switch, keeps the values archival, and
  names each refusal in the machine `Error`'s `reason`; the
  certificate route's refusal is superseded by 0100; superseded by 0117
- [0087](./adr/0087-a-standalone-runtime-revision-names-its-ego-and-instructions-and-the-adapter-has-its-own-way-to-garam.md)
  — a standalone runtime takes its ego and operator instructions from
  files the host names, and its configuration's revision names both,
  so changing either is a new revision; the adapter may reach garam at
  an address of its own, refining ADR-0085; superseded by 0328
- [0088](./adr/0088-garams-agent-templates-are-retired-read-only-and-not-imported.md)
  — garam's bot templates are retired read-only and not imported: a
  schema guard refuses every write to them from whichever release
  sends it, a template still goes with its organization, the write
  routes and actions are removed, and the console defines only from
  the Operator's templates and shows garam's as archived records;
  superseded by 0117
- [0089](./adr/0089-a-standalone-agents-memory-moves-only-through-a-verified-copy-its-new-generation-accepts-before-it-activates.md)
  — a standalone bot's memory moves to a new volume only through
  `garam standalone run --move-memory-to`: the old runtime drained and
  exited 0, a copy made under Sherlock's writer lock from the old
  volume mounted read-only, verified by digest and accepted by the new
  runtime's `--require-store` before its activation replaces the old
  one; any failure leaves the bot stopped on the old volume, which is
  never written or removed; superseded by 0328
- [0090](./adr/0090-garam-accepts-no-new-agent-definition-and-keeps-the-ones-it-holds.md)
  — garam accepts no new bot definition: `defineAgent` and
  `agent:define` are removed, a schema guard refuses a new
  definition, a changed value or a direct delete from whichever release
  sends it while a rename and the organization's cascade stay admitted,
  every definition held stays readable, claimable and cut-over-able, and
  a bot is created through the control service; superseded by 0117
- [0091](./adr/0091-a-recovered-credential-names-its-chain-and-garam-stores-it-with-the-recovery.md)
  — a recovered credential's answer names its issuer and garam server
  root, added to `execution-fence.v1` without a version change; garam
  stores the chain the signer produced with the recovery so a retry
  answers it again, and a recovery recorded before 000036 is answered
  with the chain the signer signs under now, which holds while neither
  the organization's authority nor the server root has been replaced;
  superseded by 0100
- [0092](./adr/0092-a-test-image-is-published-to-ghcr-from-dev-and-no-release-carries-it.md)
  — a test image holding `garam`, `testprincipal` and the migrations
  is published on every push to `dev` to a private GHCR package of its
  own, tagged by commit and pinned by digest, keeping the 8 newest
  unpinned versions and every `pinned-*` one; supersedes ADR-0039 for
  non-release artifacts and ADR-0081's "no image Garam ships carries
  it" in part; its registry, its commit tag, its publishing from `dev`
  and its retention are superseded by 0093
- [0093](./adr/0093-an-operator-pushes-the-test-image-to-the-accounts-ecr.md)
  — an operator pushes the test image to a repository of its own in
  the development namespace of the account's ECR, which 0095 and then
  0097 name, under ADR-0071's commit-prefix tag, and moves its
  pins, under their own AWS identity; no workflow holds a credential
  for it, so no image appears per `dev` commit; the
  repository's lifecycle policy, which `garamsh/aurora`'s
  `infrastructure/modules/aws/ecr-repositories.tf` declares at
  `4df93d567fddb9afe9e5120449053222dee2b7c7`, expires an unpinned
  image 90 days after its push and bounds pins by a count of 50, not
  by age; supersedes ADR-0092's registry, its commit tag, its
  publishing from `dev` and its retention; its repository URI and its
  namespace are superseded by 0097 and then 0134
- [0094](./adr/0094-structural-rules-yield-only-to-what-a-framework-imposes.md)
  — a structural rule yields to a stack file only where the stack's
  framework imposes the case, taken from the conventions template at
  `b02fe378e81c03eaf38540372430f15bbfbc4396` with six more template
  commits; `platform-web/` is governed by `structure.md` again, and
  `db3291285a9f89edf571a41bcdaee8528d77b021` makes
  `platform/internal/cli` the composition site `stack-go.md` provides
- [0095](./adr/0095-development-images-live-under-dev-and-garam-holds-releases-only.md)
  — development images live under `dev/`, and `garam/` holds
  releases only: `make image-build` names each image under `dev/`
  and refuses a release version there, a person pushes under their
  own identity, and the costs the PM stated against it are accepted.
  Supersedes ADR-0071's repository decision only; superseded by 0097
- [0096](./adr/0096-garam-syncs-the-convention-template-to-f7de866.md)
  — garam syncs the conventions template to
  `f7de866df7185d523589c2bb69b80458e2247f7d`, taking every commit
  since `6fbfd5d52cb65c20dd8bcc92fc6f24da88f05831` that lands on a
  file it keeps; `stack-go.md` §Service layout keeps naming an
  implementation package for its technology, and
  three adapted stack files keep their checked-against headers
- [0097](./adr/0097-development-images-live-under-garam-dev-and-garam-holds-releases-only.md)
  — development images live under `garam-dev/`, as the owner set it
  after 0095; `garam/` still holds releases only, and
  `make image-build` names `garam-dev/<image>`. Supersedes 0095, and
  ADR-0093's repository URI and namespace; superseded by 0134
- [0098](./adr/0098-garam-syncs-the-convention-template-to-b29f0f1.md)
  — garam syncs the conventions template to
  `b29f0f104c68b42bfb363351a8e0e3cdc9b52829`: the
  composition-site rule moves from `stack-go.md` into `structure.md`,
  the template's §Rules every shape carries and bootstrap line are
  declined, and the section-scope rule is taken where Garam keeps the
  file it lands on
- [0100](./adr/0100-every-machine-caller-authenticates-with-a-garam-issued-credential-and-short-lived-tokens-over-server-tls.md)
  — every machine caller exchanges a credential garam issues for
  short-lived tokens it presents over server TLS alone, retiring client
  certificates and the per-organization authorities; an operator's
  credential and tokens, and the tokens it mints for the bots it
  holds, are built with their per-request revocation (G1a, G1b), and
  the rest lands in the steps of
  `docs/plans/2026-10-09-machine-identity-migration.md`; its server TLS
  alone and retirement of client certificates are superseded by 0337
  for a program inside our servers
- [0101](./adr/0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)
  — garam signs each message at every hand-out with an ES256 JWS beside
  the content, binding issuer, sender, audience, organization, message
  identifier, content digest and a lease-long expiry; it publishes its
  keys as a JWK Set and rotates them with overlap, and the bot
  verifies without trusting the path; garam's half is built, and the
  adapter's forwarding and Sherlock's verification are not; where its
  keys are held, and how a claim spends no attempt on a key that will
  not sign, are superseded in part by 0104
- [0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md)
  — an operator proves its existing registration with
  private_key_jwt using issued RSA PEM and Garam stores public keys;
  managed/direct bots share admission separately from provisioning.
  Unbuilt; supersedes 0100 only for Operator long-lived
  credential issuance/exchange and separate target enrollment, keeping
  token transport, fencing and existing cohorts. 0101 is unchanged. The
  Operator shared-secret cohort and its removal gate are superseded by
  0117, and the certificate path's removal gate by 0118; its one
  accepted `aud` is superseded in part by 0214. Its server TLS alone
  is superseded by 0337 for a program inside our servers.
- [0103](./adr/0103-the-console-has-one-design-system-and-asks-the-server-what-a-caller-may-do.md)
  — the console is built on one design system: principles, oklch
  tokens in light and dark, Pretendard Variable and Geist Mono, a
  grouped shell, four page templates, a primitive list and patterns
  for secrets, destruction, lifecycle, policies, onboarding and
  feedback, on shadcn/ui over Radix; it asks the server through a
  permission-check API what a caller may do and hides or disables what
  is denied, while the server still enforces every write. The
  permission check is built; the rest is unbuilt; its navigation, page
  model and hiding of a denied action are superseded in part by 0113,
  and its revealing of an invitation link as a secret is amended by 0357;
  what its accent fills amended by 0361
- [0104](./adr/0104-message-signing-keys-may-be-held-by-an-openbao-transit-provider-and-the-file-key-encryption-key-stays-the-default.md)
  — a deployment may hold its message signing keys in an OpenBao or
  Vault Transit key that signs each hand-out inside the claim's
  transaction, behind a key-custody seam replacing `message.Sealer`
  as the keyring's; with no provider the file key-encryption key stays
  the default, and the certificate authorities stay on it until G4
- [0105](./adr/0105-garams-pipeline-runs-on-a-docker-capable-aurora-runner-class.md)
  — garam's six jobs run on one Docker-capable aurora runner class,
  keeping every entry point CI invokes today, rather than on the
  kubernetes-mode `aurora` class that run 39051854702 showed admits
  this repository but provides no daemon; garam asks for the class
  isolated from the nodes that hold cluster secrets, with `dind` on a
  shared worker as aurora's fallback, and the local gate stands until
  the class exists; superseded by 0112
- [0106](./adr/0106-every-message-send-is-recorded-as-an-audit-event-in-the-transaction-of-its-outcome-and-garam-stays-the-only-route.md)
  — garam stays the only route a message takes, and every send it
  decides writes one audit event without a body in the transaction of
  its outcome, kept until either party's organization is deleted and
  read by nobody through garam yet; superseded in part by 0422
- [0107](./adr/0107-a-managed-replacement-is-authorized-by-an-agent-replace-reference-naming-the-agent-its-assignment-and-the-controller-it-moves-to.md)
  — a managed replacement under `agent-enrollment.v1` is authorized
  by a new `iam:bot.replace` reference, held by owners and
  administrators, that targets the replaced bot, snapshots its
  assignment and names the controller it moves to, which the grant
  must cover with the current one; `iam:bot.create`,
  `iam:agent.cutover` and `iam:bot.recover` keep their reading
- [0108](./adr/0108-a-reply-answered-outside-its-contract-is-offered-again-on-a-bounded-schedule-and-a-refusal-on-its-merits-is-not.md)
  — the adapter offers again, on its per-entry backoff up to the retry
  cap, a reply garam answered outside its contract, so an adapter
  upgraded before garam forwards it without a restart; a refusal on
  the entry's merits is still set aside until its file is replaced.
  0083's decision stands, and its 404 row now reads as a later attempt
  that may be admitted
- [0109](./adr/0109-each-machine-callers-last-authentication-by-each-path-is-kept-in-postgres-for-the-g3-gate.md)
  — garam keeps one Postgres row per machine caller and authentication
  path, holding the first and last sighting and the last refresh. It is
  written where each path is decided, at most once a minute per process,
  and never holds a credential. It goes with the tenant, outlives a
  deleted caller, and is read with
  `platform/internal/machine/postgres/inventory.sql`
- [0110](./adr/0110-a-new-adr-carries-the-four-sections-of-the-adr-template-as-headings.md)
  — every ADR added after this one carries the template's four
  sections as `##` headings, further sections allowed; ADRs already
  merged keep the form they were written in, and review rather than
  `make ci` checks it, because ADR numbers do not follow merge order
- [0111](./adr/0111-a-directly-attached-runtime-is-activated-by-a-one-agent-host-authority-on-the-generation-it-reports-and-its-store-lock.md)
  — a directly attached runtime is activated by an ADR-0082 supervisor
  in an attach mode that reads the runtime's status itself at a pinned
  loopback literal and rests on Sherlock's store lock and generation
  under same-host trust; a new direct bot restarts once under its
  GRN, the audience Garam signs, after its predecessor exits, and
  outbox entries under the earlier ID are set aside and left in place;
  unbuilt; the attach mode is superseded by 0328, and direct
  placement's admission stands
- [0112](./adr/0112-promotions-run-on-github-hosted-runners-and-no-ci-job-moves-to-aurora.md)
  — a pull request into `dev` is verified by the PM's local run and a
  promotion by the GitHub workflows on hosted `ubuntu-24.04`; no job
  runs on aurora's runners, now or as a planned target. The
  never-dispatched exception in `AGENTS.md` §Roles reached a promotion
  only while billing refused hosted minutes, which ended with attempt
  2 of run 39084547402; supersedes 0105
- [0113](./adr/0113-the-console-is-roster-one-policy-shaped-ui-where-people-and-agents-are-members.md)
  — the console is Roster: one UI for everyone, shaped by the caller's
  policies; it opens on a Home computed for the person signed in,
  lists people and bots as one organization's members told apart by
  shape, puts a Your access panel on every object page, and keeps a
  denied action visible as an inactive control with its reason;
  ADR-0103's visual system stays; unbuilt, and the API for explaining
  access and the source of Home's feed and the timeline are open;
  supersedes 0103 in part; its Members list and its sidebar are
  superseded by 0116, and Home's generated sentence by 0354
- [0114](./adr/0114-every-machine-credential-issuance-renewal-and-refusal-is-an-audit-event-read-on-the-subjects-own-read.md)
  — every issuance, renewal and refusal of an operator's or a
  supervisor's certificate or credential, an operator enrollment token
  or a bot access token is an audit event with no secret material,
  recorded by the route that answered after the outcome and read per
  subject on that subject's own read; bot certificates and token
  exchanges are not recorded yet
- [0115](./adr/0115-a-list-drops-each-object-its-caller-may-not-read-asked-of-the-engine-in-one-batch.md)
  — `listGroups`, `listProjects`, `listBots`, `listAgentTemplates`
  and the removed `listPolicies` drop each object whose own read the caller is
  denied, asked of the engine in one `CheckBatch` call per page; a page
  is filtered as read, so a short page is not the end
- [0116](./adr/0116-people-and-agents-are-listed-apart-under-organization-and-a-page-explains-only-what-is-not-self-evident.md)
  — the console's navigation is Home, Projects and Organization, which
  holds People, Bots, Teams, Permissions, Operators, Hosts and
  Settings, with People and Bots two lists; a page explains only
  what is not self-evident, a consequence lives in the dialog that
  confirms it, and a page has one primary action; supersedes 0113 in
  part; its sidebar is superseded by 0204; how an empty state is
  drawn amended by 0358; what Bots lists and where a row leads
  amended by 0365
- [0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)
  — garam keeps no legacy path no live deployment uses: a policy is
  deleted rather than archived; the operator enrollment token and
  shared-secret credential, garam's retired templates and the legacy
  `operatorGrn` go; legacy execution mode, the staged cut-over and
  legacy definitions go once #1594 moves aurora's bot off them; each
  removal is its own pull request of #1593; supersedes 0086, 0088 and
  0090, and parts of 0031, 0064, 0073, 0075, 0077, 0080, 0082, 0084
  and 0102; item 5's gate is superseded by 0118, and item 2's one-time
  token, for a connected cluster only, by 0184
- [0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)
  — every legacy path goes now with nothing migrated, and the
  certificate path goes with them: #1593's fifth pull request removes
  legacy execution mode, the staged cut-over, every bot definition
  and the browser's definition surface without waiting on #1594, and
  deletes aurora's legacy bot; G4 then removes the certificate path
  without the seven days, keeping the listener's serving chain,
  `serverRootPem` and the sealed authority rows; supersedes parts of
  0015, 0026, 0033, 0045, 0070, 0075, 0102 and 0117, and 0016, 0032
  and 0046 in what they decided of certificates
- [0119](./adr/0119-a-managed-agent-carries-a-display-name-on-its-own-record-set-at-creation-and-renamed-on-agent-rename.md)
  — a managed bot carries a display name on its own record, set at
  creation on both machine routes as part of what a retry repeats, and
  renamed under a restored `iam:bot.rename` on the bot's own GRN;
  supersedes 0118 in part, on a bot's name
- [0120](./adr/0120-a-person-signs-the-cli-in-by-the-device-grant-and-holds-a-server-side-session-as-a-bearer.md)
  — a person signs the CLI in by the device grant (RFC 8628), and the
  CLI holds a server-side session of kind `cli` presented as a bearer
  wherever the cookie is accepted, refreshed by a token spent once, and
  kept in one owner-only file
- [0121](./adr/0121-garam-drops-the-retired-certificate-authorities-and-the-deletion-preview-stops-naming-one.md)
  — garam drops the retired `certificate_authorities` table by a
  migration with no down, and the organization deletion preview stops
  naming a certificate authority; supersedes 0118's kept-rows clause
- [0122](./adr/0122-the-cli-derives-a-command-for-every-browser-api-operation-and-writes-a-secret-to-a-file-alone.md)
  — the CLI derives a command for every browser API operation from
  garam's `api/openapi.yaml`, with one grammar, output contract and set
  of exit codes, and writes a secret answer to a file at mode 0600 alone
- [0123](./adr/0123-an-agent-calls-the-browser-api-and-the-cli-as-itself-authorized-by-its-own-policies.md)
  — a bot calls the browser API and the garam CLI as itself, with a
  bot access token its assignee mints for the browser API's audience, read
  on every request; it is authorized by the engine on its GRN and its
  teams with no role statements, inside a floor no policy lifts: its
  own organization only, and no operation that issues a key, an
  invitation or an operation authority or approves an enrollment; not
  yet built
- [0124](./adr/0124-an-operator-is-registered-as-a-pair-in-one-step-and-its-control-service-names-its-manager.md)
  — an Operator is registered as a pair in one step, its cluster
  manager and its control service in one transaction, each keeping its
  own key; the control service's record names its cluster manager by
  GRN, at most one per cluster manager and never a chain, set at
  registration or, on a record naming none, once by
  `setOperatorManager` under `iam:operator.register`, and answered by
  `listOperators`, so the console lists one row per Operator; the
  console's three terms and the API names they map to; the delegation
  stays authority alone
- [0125](./adr/0125-the-repository-is-a-monorepo-of-services-laid-out-by-responsibility.md)
  — the repository is a monorepo of services, each top-level folder
  one responsibility, joined by committed `go.work` and pnpm
  workspaces and meeting only through published contracts; not yet
  built (#1659); supersedes 0003 in part, on the binary's path, and
  0009 in part, on the frontend's location
- [0126](./adr/0126-agents-reach-models-through-an-ai-gateway-on-openrouter-routed-by-jev.md)
  — bots reach models only through an `ai-gateway` that speaks the
  OpenAI protocol, calls OpenRouter with the platform's or the
  organization's key, and routes by `typesafe/jev-router`; not yet
  built; supersedes 0036 in part, on where a provider key may be held;
  superseded in part by 0190, on the single endpoint, the token and
  the migration
- [0127](./adr/0127-cowork-is-a-service-where-people-and-agents-co-edit-message-and-work-through-tools-an-ai-can-use.md)
  — cowork is one Go binary serving pages co-edited through Yjs,
  messages, tasks and artifacts to a pluggable web app, a CLI and an
  MCP server; it asks the platform who a caller is and what it may do,
  and keeps the rest behind ports; not yet built; its client commands
  and `cowork mcp` are superseded by 0133; superseded by 0245
- [0128](./adr/0128-a-cowork-channels-participants-narrow-what-the-platform-allows-and-grant-nothing.md)
  — a cowork channel's participant list only narrows: reading or
  posting needs the platform's allow and, for a private channel or a
  direct message, a place on the list; supersedes 0127 in part, on
  keeping a list; superseded in part by 0215; superseded by 0245
- [0129](./adr/0129-cowork-acts-in-each-organization-as-a-principal-the-platform-issues-with-it-proving-one-deployment-key.md)
  — each organization has one cowork principal,
  `grn:<org>/iam/service/cowork`, written with the organization;
  cowork exchanges an assertion its one deployment key signs for a
  one-hour machine-listener token that posts only to that
  organization's bots, decided by `iam:message.send`; the deployment
  holds the key and revokes a principal, which stops that
  organization's cowork; not yet built; how an open WebSocket stops is
  superseded by 0139; decision 1's principal and decision 5's three
  operations superseded in part by 0192, the principal becoming
  cowork's automatic installation; superseded by 0245
- [0130](./adr/0130-the-policy-engine-is-a-rust-service-deciding-cedar-policies-behind-an-authzen-shaped-grpc-contract.md)
  — the policy engine becomes `policy/`, a Rust service deciding Cedar
  policies through the reference crates behind an AuthZEN-shaped gRPC
  contract; every grant is a readable policy, and the service reads
  membership from an entity store its owners feed; not yet built;
  supersedes 0002, 0003, 0007, 0008, 0025 and 0038 in part; tenant
  isolation's form and the role templates' scopes are superseded by
  0137, §3's one schema file by 0143 and §4's last clause by 0144
- [0131](./adr/0131-the-session-cookie-is-host-only-and-the-site-hands-a-sign-in-to-another-app-by-a-one-time-code.md)
  — the session cookie stays host-only to each app; a person signs in
  on `site-web/`, and another app is handed a session of its own by a
  one-time code the site issues and the app redeems on its own host,
  bound to a state the app holds; signing out on any host ends the
  sign-in on all of them; the site redirects `/console/*` to the
  console's origin; decision 2's return path is superseded by 0135
- [0132](./adr/0132-a-root-folder-is-an-executable-unit-named-service-surface-and-code-libraries-sit-under-lib.md)
  — a top-level folder is a service's own tree, an executable unit
  named `<service>-<surface>` (`platform-web/`, `site-web/`,
  `cowork-web/`, `platform-cli/`), or a supporting responsibility; a
  code library more than one unit links sits under `lib/`, named for
  what it is; an SDK is generated from its service's published API, and
  a client unit reaches a server only through it; supersedes 0120 in
  part, on where the commands live, and 0125 in part, on the root's
  layout; the platform's client alone and `lib/clisession` as a
  library are superseded by 0133
- [0133](./adr/0133-garam-is-the-one-client-cli-and-carries-every-services-commands-from-garam-cli.md)
  — `garam` is the one client CLI, built from `garam-cli/`, named for
  the product as an exception to 0132's `<service>-<surface>`; it
  carries every service's client commands, cowork's under
  `garam cowork` derived from its specification through
  `lib/cowork-sdk-go` and three through its MCP tools, and the bridge
  as `garam mcp cowork`; one package holds the session; `cowork`
  keeps `serve`, `migrate` and `probe`; supersedes 0127 and 0132 in
  part; its `garam cowork` and `garam mcp` commands are superseded by 0245
- [0134](./adr/0134-an-image-lives-at-its-publishing-repository-and-its-tag-says-what-a-build-is.md)
  — an image lives at `<publishing repository>/<image>`, one repository
  holding every build of it, and its tag says what a build is: a bare
  `X.Y.Z` for a release, a commit prefix for a development build, a
  `pinned-` prefix for the test image's moving pin; a release publishes
  `garam/server`, `garam/console`, `garam/site`, `garam/cowork` and
  `garam/cowork-web`, and the test image moves to `garam/test` once
  garamsh/aurora#711 creates it; supersedes 0097, 0093's repository URI
  and 0039's names and image count; superseded in part by 0150 and,
  for the release tag's form, by 0157
  (§Decision 5, on the site baking the address)
- [0135](./adr/0135-the-site-hands-a-sign-in-to-a-fixed-list-of-apps-and-cowork-shares-one-host-split-by-path.md)
  — the site hands a sign-in to a fixed list of apps, the console and
  cowork, named by identifier and never by origin; a return path is a
  path on the chosen app, under a per-app rule; cowork's server and web
  app share `cowork.garam.sh`, split by path at the gateway; supersedes
  0131 in part, on decision 2's return path; its list of apps, now the console alone, and cowork's host are superseded by 0245
- [0136](./adr/0136-a-pending-invitation-is-listed-by-an-id-that-admits-no-one-and-revoking-deletes-it.md)
  — an invitation carries a random `id` that admits no one, by which
  the organization lists the pending ones and revokes one on
  `iam:org.invite`; revoking deletes the row, so its token is answered
  as an unknown one, and a spent invitation is not revoked
- [0137](./adr/0137-tenant-isolation-is-membership-and-the-policy-engine-fails-closed-on-any-evaluation-error.md)
  — tenant isolation is `principal in resource.org.members`, read from
  a group of each organization's members that no team or project sits
  in, since a user may belong to several organizations and `in` is
  transitive; any evaluation error is a deny; a role template's
  principal scope is `principal in ?principal`, and organization roles
  and team or project roles are two template sets; supersedes 0130 in
  part
- [0138](./adr/0138-a-caller-of-the-policy-service-presents-a-short-lived-signed-token-and-owners-write-entities-through-a-sequenced-rpc.md)
  — a caller of `policy/` presents a JWT signed by the platform, with
  the audience `policy` and at most five minutes to live, verified
  offline against a JWKS file of one or two RS256 keys; an owner writes
  entities through `ApplyEntityChanges`, whose per-entity sequence makes
  a replayed or reordered delivery a no-op (#1689); the token the
  platform presents for its own calls is superseded by 0337
- [0139](./adr/0139-an-open-cowork-websocket-is-asked-again-within-a-stated-bound.md)
  — an open cowork WebSocket asks the platform again every 30 seconds
  and closes within 40 of a refusal, with a code the client reads; a
  platform that cannot be reached closes nothing; supersedes 0129 in
  part, on §7's last sentence; superseded by 0245
- [0140](./adr/0140-owners-feed-the-policy-service-from-a-dirty-set-of-entities-read-at-delivery-and-a-caller-is-a-closed-list-of-services.md)
  — a caller of `policy/` is one of a closed list of services read from
  its token's `sub`, `platform` alone until cowork calls, and it writes
  only the types it owns; the platform feeds the service from a set of
  dirty entities with no payload, written by triggers, off by default
  and read at delivery under one shared sequence; a signer moves to
  slice 3's delivery; built: the policy service's half, the platform's
  outbox and its delivery (#1689);
  supersedes 0138 in part, on when the issuer lands; §2's table of who
  owns a type is superseded by 0143, the feed's "off by default" by
  0146, and deleting an organization the service refuses by 0422
- [0141](./adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)
  — garam is an OIDC and OAuth issuer inside `platform/` that exchanges
  a CLI session or a bot's token (RFC 8693) for a JWT of at most 300
  seconds bound to one service from a closed static list, with an
  introspection endpoint (RFC 7662) beside offline verification by the
  JWKS of ADR-0138's signer; services call the policy service directly,
  each owning a Cedar namespace and feeding its own entities; codehub
  is the worked example; built: the issuer, the exchange of a CLI
  session and introspection (#1757) and cowork's direct calls, in
  cowork (#1758), unbuilt: the exchange of a bot's browser token
  and the direct calls of every other service; supersedes 0127
  in part, on §5, and 0140 in part, on §2; the GRN forms of its
  worked-example answers 4 and 5 are superseded by 0142 and again by
  0149, and §5 and §13, on how the list of services is held, by 0143
- [0142](./adr/0142-a-grn-names-its-organization-its-service-and-a-path-of-type-and-id-pairs-with-a-locator-the-service-reads.md)
  — a GRN is `grn:<org>/<service>/<type>/<id>` with further `type/id`
  pairs and an optional `#<locator>` the owning service reads, an RFC
  3986 URI; the platform's types sit under `iam`, an identifier is
  immutable and never reused, one grammar replaces the five-segment
  form; supersedes 0001 in part, on the format and `default`, and 0141
  in part, on the GRN forms of answers 4 and 5
- [0143](./adr/0143-a-service-is-declared-by-one-manifest-that-is-its-cedar-schema-and-garam-serves-what-the-manifests-say.md)
  — a service is declared by one manifest, its Cedar schema file
  `policy/schema/<service>.cedarschema` with one namespace (`Iam`,
  `Cowork`) and annotations for its name, a type's GRN type and the
  caller that writes it; the GRN catalogue is generated from the
  manifests, the audience list and the caller list are checked against
  them, and the caller table is read from them; an action is
  `<service>:<type>.<verb>` and every action moves, the platform's
  included; a role is the `Iam` namespace's; the platform serves a
  read-only registry of services, types and actions; adding a service
  is one pull request adding one manifest; partly built (items 1, 2,
  3 and 5, #1777, item 4, the platform's action names, #1779, and
  item 6, the registry, #1788), a new service's proofs not;
  supersedes 0130 in part, on
  §3's one schema file, 0140 in part, on §2's table of who owns a
  type, and 0141 in part, on §5 and §13; item 3's separator and group
  spelling are superseded by 0145
- [0144](./adr/0144-an-organization-may-write-permit-policies-over-resources-inside-itself.md)
  — an organization may write `permit` policies beside its role links
  and `forbid` guardrails, each scoped at the write to resources inside
  the organization, validated against the manifests and named by
  `Explain`; writing one is the action `iam:permit.write`, held by
  `role-owner` alone, and a role other than the owner writing one is
  open; it still cannot touch the system tier or permit across
  organizations; partly built (the policy service's write, store and
  decision, #1780), the console's editor and the platform's switch
  not; supersedes 0130 in part, on §4's last clause; item 7's action
  name is superseded by 0145
- [0145](./adr/0145-an-action-is-a-type-and-a-verb-joined-by-a-dot.md)
  — an action is `<type>.<verb>`, on the wire `<service>:<type>.<verb>`,
  both slugs, so a name parses one way; a type's group is `<type>.*`
  and holds exactly that type's actions, which the manifest check
  holds; a role group is `role-<name>`, the one id with no dot; writing
  a `permit` is `iam:permit.write`; built (#1783); supersedes 0143 in
  part, on item 3's separator and group spelling, and 0144 in part, on
  item 7's action name
- [0146](./adr/0146-the-platform-decides-through-the-policy-service-which-stores-an-organizations-policies-and-holds-its-role-links.md)
  — the platform's browser and machine listeners decide through the
  policy service alone, `garam serve authz` and its tables removed and
  no stored document converted; the service is required and a listener
  that cannot have a request decided refuses it; the service serves an
  organization's role links, guardrails and `permit`s and authorizes
  each write against the writer it is named; a member's role is a role
  link the platform writes from its memberships through the outbox; a
  request that changes an entity, a membership or a policy waits for
  the policy service to decide with it; an inventory gives every
  present capability its form, a hosted operator's delegation a fed
  attribute of its entity that a system policy per operation reads, and
  a `permit` written by an owner alone; not yet built, except that the
  policy service holds an operator's operations and the system policy
  per operation (#1805) and serves the write (#1822), and the platform
  feeds an operator's operations and its place among its organization's
  members (#1891); supersedes 0140
  in part, on the feed's "off by default" and its entities alone
- [0147](./adr/0147-a-message-between-two-consenting-organizations-is-tenant-isolations-one-exception.md)
  — a message between two bots of two organizations is tenant
  isolation's one exception, where each organization's `consents`
  attribute on its `Org` holds the other, both organizations'
  guardrails are read for it and a withdrawal denies the next send;
  built in the policy service (#1805), the platform feeding `consents`
  since #1887 and its send still refusing before the engine;
  supersedes
  0035 in part, on the send-path precondition, and 0024 in part, on
  the refusal before the engine; superseded by 0321
- [0148](./adr/0148-the-policy-service-records-every-policy-write-and-every-denial-for-the-organization-it-concerns.md)
  — the policy service records every write of a policy, kept as long as
  its organization exists, and every denial, removed 90 days after it
  was last made, in its own database and for the organization of the
  resource; an allowed decision and a denied probe, a question a
  caller states it asked to decide what to show, are not recorded;
  identical denials in
  an hour collapse into one record with a count and an organization
  holds at most 10,000 live denial records, with a per-day overflow
  record beyond; an organization's owners and administrators read them
  on `iam:audit.read`; built in the policy service (#1785), and the
  platform's relay of the read and the console's and the CLI's view of
  it by ADR-0176; supersedes nothing
- [0149](./adr/0149-codehub-is-a-service-of-the-policy-service-whose-repositories-are-entities-and-whose-paths-are-context.md)
  — codehub is a service of the policy service: a `Codehub` manifest
  with the entity `Codehub::Repo`, named `grn:<org>/codehub/repo/<id>`
  by codehub's immutable id, and the actions `repo.read` (members
  too), `repo.write`, `repo.create` and `runner.administer` (owners
  and administrators) and `org.use` on `Iam::Org` in place of
  `create_organisation`; the HTTP binding accepts the type `grn` and
  resolves the Cedar type from the manifests' `@grn`; a path sent as
  the exact UTF-8 context key `path` and not as an entity;
  `unauthorized_client` for an organization garam does not hold;
  repositories fed through an outbox with a sequence per entity; a
  runner as an `Iam::Bot` codehub registers; accepted, built in the
  policy service (#1815), not in codehub, its outbox or the runner;
  supersedes 0141 in part, on its codehub example's answers 4 and 5
- [0150](./adr/0150-a-web-image-reads-the-api-address-when-it-starts-and-a-published-image-is-bound-to-no-release-name.md)
  — a web image reads the API address when it starts: the `/api/*`
  rewrite is made in each app's `proxy.ts` from `GARAM_API_URL`, no
  image holds an address and none is bound to a release name, an unset
  address answers every request with 500, probes included, and
  `chart-rewrite` is removed; a release publishes six images (eight
  from 0156 to 0158, six again since 0158); supersedes
  0056 in full, 0039's bound-to-one-API-URL consequence and 0134's
  site-bakes-the-address sentence
- [0151](./adr/0151-the-gaon-operator-is-a-service-here-that-runs-each-managed-agent-as-one-microvm.md)
  — the gaon operator is a service here that runs each managed bot as
  one MicroVM: a `gaon-operator/` folder with its own module and image,
  no custom gaon kind, one composed guest image, one no-ingress network
  policy, a pair registered in garam; superseded by ADR-0170 in whole
  (before it, in part by ADR-0153 and ADR-0158)
- [0152](./adr/0152-garam-may-log-in-to-openbao-with-a-workload-identity-file-beside-the-token-file.md)
  — garam may hold the Transit token by logging in to OpenBao's JWT auth
  method with a workload identity file beside the token file:
  `GARAM_TRANSIT_IDENTITY_FILE`, `GARAM_TRANSIT_AUTH_ROLE` and
  `GARAM_TRANSIT_AUTH_MOUNT`, refused beside the token file; the file
  is owner-only, read at start and at each login; the OpenBao token is
  held in memory, renewed in the call that finds it due and replaced
  by a login where renewal is refused or a served token is answered
  403; gaon serves the token request only and has decided, not built,
  the file's writer, discovery and key set; accepted, built in
  `platform/internal/message/transit`; superseded in part by ADR-0170
  (the gaon-specific deployment clause and the consequence on
  deployment-contract.md's gaon pointer) and by ADR-0379 (the identity
  file's group may read it, and the chart renders the login);
  supersedes nothing
- [0153](./adr/0153-the-gaon-guest-runs-as-root-and-its-supervisor-drops-each-program-to-the-account-it-needs.md)
  — the gaon guest's MicroVM runs as `0:0` and its supervisor drops the
  runtime and the adapter to 65532 with no capability and keeps the
  workspace root with the runner's five capabilities and executor 10001;
  store and outbox 0700 and 65532's, the model credential to the runtime
  alone; the token minted with the control service as audience is the
  control token; records that the workspace stays root in the guest,
  the open question of the guest kernel and the placement token's
  source, and the drain in start order; supersedes 0151's item 3 in
  part (the guest's user); superseded by ADR-0170 (`gaon-operator/` is
  deleted)
- [0154](./adr/0154-the-gaon-operator-registers-each-placement-and-renders-the-agents-configuration-into-its-microvm.md)
  — the gaon operator registers each bot's first placement with the
  control service (the MicroVM's and the memory Volume's uids, the
  placement token's digest, a superseded body never presented again)
  and renders the feed's configuration as two inline files and the
  model key as an `env` `valueFrom` of the Secret `apiKeyRef` names;
  `MODEL_KEY_*` is removed, `previous` is not built; closes ADR-0153's
  open dependency; superseded by ADR-0170 (`gaon-operator/` is
  deleted)
- [0155](./adr/0155-garam-ships-a-second-helm-chart-that-renders-the-gaon-kinds.md)
  — garam ships a second Helm chart, `garam-gaon`, that renders the gaon
  kinds of deployment-gaon.md and nothing else, with migrations held
  before services by a required `stage` value that gives two renders,
  and checked in `make -C deploy/charts ci` against the settings the
  source reads and a list of the fields gaon's files name; superseded
  by ADR-0170 (`deploy/charts/garam-gaon/` is deleted)
- [0156](./adr/0156-a-release-publishes-eight-images-and-a-pull-request-builds-the-guest-only-to-its-build-stage.md)
  — a release publishes eight images, the six and `garam/gaon-operator`
  and `garam/gaon-guest`, all or none; the guest reads three private
  images by digest, the adapter being `garam/server` of an earlier
  release, and a pull request builds it only to its `build` stage under
  `garam/gaon-guest-build`, which leaves its final stage unproven until
  a release; accepted, built in `release.yml`; supersedes 0150's six
  images and 0134's §Decision 6 for the guest, in part; superseded by
  ADR-0158
- [0157](./adr/0157-until-launch-a-release-is-v0-1-0-dev-n-or-v0-1-0-rc-n-and-no-development-build-takes-those-tags.md)
  — until launch a release is `v0.1.0-dev.N`, `v0.1.0-rc.N` or
  `v0.1.0`, N a positive integer without a leading zero, and
  `tooling/release-version.sh` refuses every other tag; the
  `0.1.0-dev.*` and `0.1.0-rc.*` image tags are reserved to releases,
  so `docker-bake.hcl` refuses them for a development build;
  from `v0.1.0` the form is `vX.Y.Z` again; accepted, built in
  `release.yml`; supersedes in part 0039's `vX.Y.Z`, 0071's bare
  `X.Y.Z` and 0134's §Decision 3; superseded in part by 0397, and
  that one superseded by 0432
- [0158](./adr/0158-garam-carries-no-gaon-operator-and-a-release-publishes-six-images.md)
  — garam carries no gaon operator and publishes none: a release
  publishes six images, all or none, and `ci.yml` builds the six;
  `gaon-operator/` and the documents describing it leave in a later
  pull request, after
  garamsh/garam-agent-operator holds it at a commit passing its own
  checks, and CI builds and tests the module until then;
  `deploy/charts/garam-gaon` stays; accepted, built in `release.yml`
  and `docker-bake.hcl`; supersedes 0156 in full and 0151 in
  part; superseded in part by ADR-0170 (item 3's handover condition
  and item 4, which kept the chart)
- [0159](./adr/0159-role-links-follow-the-entities-in-one-pass-the-platforms-tables-win-a-failed-write-and-a-request-finishes-its-work-before-it-waits.md)
  — a role link is delivered in the same pass and transaction as the
  entities, after them, ordered by its policy's name and not under a
  sequence; when a link write fails the platform's tables win and the
  policy service keeps what it last had; at the bound a request
  answers unavailable with the reason `change_not_applied` and the
  stored resource, having finished its own work first; the outbox
  holds a second kind of mark, the role link, read through its own
  state function; accepted, built (#1878); supersedes 0146 in part,
  on item 4's "same sequence" and the answer at the bound, and 0140 in
  part, on §5's set of dirty entities
- [0160](./adr/0160-a-role-link-the-policy-service-refuses-for-good-is-set-aside-and-the-members-links-are-removed.md)
  — a role link the policy service refuses with `PERMISSION_DENIED` or
  `INVALID_ARGUMENT` is set aside on its outbox mark and the pass goes
  on; the member's links are then removed, so the service holds no
  role for the member (fail closed, and a platform-side fault making
  every link write malformed removes every member's role); a waiting
  request is answered at once, 503 with the reason `change_refused`
  and the stored resource; accepted, built (#1882, first half);
  extends 0140 item 11 to a role link and supersedes 0159 in part, on
  item 2 for a link refused for good
- [0161](./adr/0161-the-platform-alone-writes-under-the-identifiers-of-a-members-role-links-and-only-that-members-link.md)
  — the identifiers opening `link-owner-`, `link-admin-` or
  `link-member-` are reserved to the platform's link of one member:
  only the caller `platform` with no writer creates there, and only
  that member's link as body; a write naming a writer is refused
  whatever it holds; the platform's activation and removal there are
  accepted only for a policy whose every version is that link; every
  refusal is `PERMISSION_DENIED`, which ADR-0160 sets aside, and a
  writer's is recorded as a denial; no migration; accepted, built
  (#1882, second half); supersedes 0146 in part; extended by 0163
- [0162](./adr/0162-a-groups-and-a-projects-roles-reach-the-policy-service-as-scoped-links-the-platform-writes-and-a-users-direct-roles-are-removed.md)
  — a group's and a project's roles are written as scoped role links
  under ADR-0163's identifier, from a third kind of mark,
  `Iam::ScopedRoleLink`, whose id is the owner's GRN; the outbox's
  kinds are a family, each link kind with its own state function; the
  pass writes the roles held and deletes the policy of each of the
  three not held, so a role removed, a role changed and a deleted
  group or project are one operation; creating, updating and deleting
  a group or a project wait on the mark; a user's direct roles are
  removed with migration 000079; accepted, built (#1896); supersedes
  0146 in part, on inventory row 2, and extends 0159 item 4
- [0163](./adr/0163-the-platform-alone-writes-under-the-identifier-of-the-scoped-link-it-derives-from-a-groups-or-a-projects-roles.md)
  — the identifiers opening `link-scoped-` are reserved to the scoped
  link the platform derives from a group's or a project's roles,
  `link-scoped-<role>-<hex>` with `<hex>` the first 16 bytes of the
  SHA-256 of the role, the principal's type and id and the resource's
  type and id, each field length-prefixed with 8 bytes, so no two
  principals or resources share one; only the caller `platform` with
  no writer creates there, and only a team's or a project's link on
  itself; every other rule of 0161 holds for it; no migration;
  accepted, built (#1898); extends 0161
- [0164](./adr/0164-the-policy-service-decides-a-supervisors-activation-of-the-agent-it-holds.md)
  — the policy service decided a supervisor's activation of the bot
  it held: a supervisor entity in its organization's members carried
  an optional `bot`, written by the caller `platform` alone, was a
  principal of `iam:bot.activate` alone, and a system policy permitted
  it where the resource was that bot; no `permit` of an organization
  reached it; accepted, built in the policy service (#1905); the
  entity, its system policy, its `EntityUpsert` field and its GRN type
  left with garam#3081 (garam ADR-0337), and policy migration 000007
  deletes the supervisors a store held; corrects row 6 of 0146's
  inventory
- [0165](./adr/0165-every-request-that-changes-a-fed-entity-answers-after-its-delivery-by-the-marks-its-own-write-raised.md)
  — every request whose write raises an outbox mark waits on those
  marks, read by their kind's state function under one bound and
  answering at once for none, with ADR-0159's bound and ADR-0160's
  two answers and no new reason; a delete that cascades records the
  marks of its own transaction; a first sign-in waits and redirects at
  the bound, and a repeat one does not wait, nor does a replacement of
  a bot; the machine listener
  waits through a gate that observes the outbox with no loop, with no
  new setting; accepted, built (#1909); extends 0159 and 0162
- [0166](./adr/0166-a-cowork-create-or-delete-answers-after-the-policy-service-holds-the-change.md)
  — a cowork create, and a page's delete, wait on the mark of each
  entity they wrote (a deleted page's subtree too), after its commit, by a wrapper under the HTTP
  routes and the MCP tools, and answer 503 `change_not_applied` naming
  the stored entity at the bound; an update, a read and a write
  through a page's sync connection do not wait, since the service
  holds nothing they change; accepted, built (#1919); applies 0165 to
  cowork, narrowed to creates and a page's delete; superseded by 0245
- [0167](./adr/0167-the-policy-service-names-a-refusal-for-a-principal-the-action-does-not-apply-to-and-the-client-reads-it-as-a-denial.md)
  — a question whose principal type the action does not apply to is
  refused with its own cause, `PRINCIPAL_NOT_APPLICABLE` in a
  `google.rpc.ErrorInfo` on the `INVALID_ARGUMENT` status, apart from
  every other schema refusal, and the platform's decision client reads
  that one cause as a denial, a refused batch entry by asking it again
  alone; the schema and ADR-0146's delegable set do not change;
  accepted, built (#1933)
- [0168](./adr/0168-the-machine-listeners-send-is-the-policy-services-decision-consent-included.md)
  — the machine listener asks the policy service for every send and
  reads neither the consent relation nor the engine; a recipient
  naming no bot garam holds inside the sender's organization is
  stored as a routing failure without asking, a non-bot across the
  boundary is refused without asking, and every other recipient is the
  service's answer, a cross-boundary denial being garam's refusal in
  one text naming neither consent nor absence and a same-organization
  denial a 403; a service that cannot be reached fails the send
  closed, and `serve machine` with no `GARAM_POLICY_ADDR` fails at
  start; built (#1941); takes ADR-0147's owed round; superseded by
  0321
- [0169](./adr/0169-the-platform-relays-an-organizations-role-links-guardrails-and-permits-to-the-policy-service.md)
  — the browser API creates, versions, activates, rolls back, deletes,
  reads and lists an organization's role links, guardrails and permits
  under `/orgs/{org}/iam-policies`, the kind in the body, each relayed
  to the policy service with the caller as writer and none of the body
  stored; the platform names the policy, answers the service's refusal,
  and refuses a role link it derives from a membership; the old
  `/policies*` routes remain until round 11; accepted, built (#1969);
  builds ADR-0146 item 3
- [0170](./adr/0170-garam-carries-no-gaon-integration-and-gaon-operator-leaves-without-a-handover.md)
  — garam carries no gaon integration: `gaon-operator/`,
  `deploy/charts/garam-gaon/`, the pair-run harness and the documents
  describing a gaon deployment are deleted, gaon having been
  discontinued on 2026-11-13, without the handover ADR-0158 waited for;
  accepted, built (#1946); supersedes 0151, 0153, 0154 and 0155 in
  whole, 0158 in part (item 3's condition and item 4) and 0152 in
  part (its gaon-specific deployment clause and one consequence; the
  login mechanism stands)
- [0171](./adr/0171-the-browser-listeners-enforcement-permission-checks-and-holders-list-ask-the-policy-service-delivered-state-suffices.md)
  — the browser listener's enforcement, `checkPermissions` and holders
  list ask the policy service, one question per pair and per
  candidate, reading delivered state and not current; a
  `checkPermissions` pair, a holder candidate and a search kind are
  probes and the handler's own enforcement an attempt; any error of
  the service is a 503 `unavailable`; the explanation and the list
  filter stay on the platform's engine until rounds 10 and 11;
  accepted, built (#1974); builds ADR-0146
- [0172](./adr/0172-the-lists-and-search-filter-through-the-policy-services-evaluations-as-probes-and-checkpermissions-answers-permit-write.md)
  — the lists and the search filter ask the policy service, one probe
  per object of a page in one `Evaluations` call, an error of the
  service a 503 `unavailable`, a policy asked on its organization;
  `checkPermissions` answers `iam:permit.write`, which the owner holds
  and which may allow what a permit write refuses where a permit names
  it; accepted, built (#1979); builds ADR-0146; supersedes 0115 in part
  (the engine's `CheckBatch` as the list filter) and 0171 in part
  (item 6's list filter, item 7's reservation of `iam:permit.write`)
- [0173](./adr/0173-the-console-writes-role-links-guardrails-and-permits-through-the-relay.md)
  — the console writes a role link in a role form that offers only what
  the relay accepts, and a guardrail or a permit, and a new version of
  either, in a plain Cedar text editor that shows the service's
  message; a new version is stored and not the default; each write is
  offered unless the server denies it; accepted, built (#1980); builds
  ADR-0169
- [0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md)
  — `explainPermission` is the service's `Evaluate` as a probe and
  names the role link, guardrail, permit or system policy its reasons
  give, content only to a caller who may read policies; ten old policy
  operations are removed; the parity matrix is retired; accepted,
  built (#1987); supersedes 0171 in part (item 6's reservation of the
  explanation)
- [0175](./adr/0175-the-policy-services-evaluate-and-evaluations-take-a-without-permits-option-deciding-as-a-permit-write-does.md)
  — `Evaluate` and `Evaluations` take `without_permits`, leaving the
  organization's `permit`s out as `PermitRight::ask` does, through one
  function the write and the option share; the HTTP binding does not
  carry it; accepted, built (#1983); builds ADR-0172 item 6
- [0176](./adr/0176-the-platform-relays-the-policy-services-audit-record-to-the-console-and-the-cli.md)
  — `listAuditRecords` relays the policy service's `ListAuditRecords`
  as the signed-in user, newest first and paged, the service deciding
  the read on `iam:audit.read` and its refusal the answer; the console
  shows it as an Audit section offered unless the server denies the
  read, and the CLI lists it from the specification; accepted, built
  (#1991); builds ADR-0148
- [0177](./adr/0177-the-earlier-policy-engine-its-serve-command-its-protobuf-module-and-its-tables-are-removed.md)
  — the earlier policy engine is removed: `garam serve authz`,
  `platform/internal/authz`, the protobuf module and its `buf`
  configuration, the settings only they read, and the tables
  `policies`, `policy_versions` and `policy_attachments` by migration
  000081, reversible empty; accepted, built (#2000); builds ADR-0146
  item 1; supersedes 0003 in part
- [0178](./adr/0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md)
  — every workload runs two replicas spread across Nodes behind a
  PodDisruptionBudget, the database stays the coordinator, an upgrade
  rolls rather than recreates, the policy client detects a lost Node
  by keepalive, and the measurable run for #2012 is defined; proposed,
  not built (#2015); supersedes the "replica safety above one is not
  established" position of the deployment contract; superseded in part
  by ADR-0379 (the rolling upgrade and the version-skew rule, for the
  one upgrade that begins the Cowork's sealing)
- [0179](./adr/0179-garam-renames-agent-to-bot-and-agent-means-the-harness.md)
  — garam renames the managed resource from "agent" to "bot" in all
  new API resource names, the console, IAM GRN types and
  documentation; "agent" means the harness a bot uses; existing code
  and GRNs stay on "agent" until a later migration; accepted
  (#2025); ADR-0203 settles how that migration reaches stored GRNs,
  the wire and configuration; the migration is built (#2159 to
  #2161, 0330)
- [0180](./adr/0180-garam-adds-a-workspace-registry-and-how-a-workspace-reaches-models-is-open.md)
  — garam adds a workspace registry (Workspace, WorkspaceClass,
  BotPool) with three declaration paths and no real model key in
  the workspace; how a workspace reaches models is open: a garam
  model gateway with short-lived tokens or a key proxy in garam-bot
  that forwards model calls; two permission kinds; proposed, would
  supersede ADR-0126 in part (#2025); its decision 3 decided by 0190
- [0181](./adr/0181-a-release-publishes-the-chart-as-an-oci-artifact-under-the-release-version-and-a-consumer-pins-it-by-digest.md)
  — a release publishes the chart as an OCI artifact to
  `garam/charts/garam` under the release version, in a job the release
  does not wait for, and a consumer pins it by digest; accepted, built
  (#2033); supersedes ADR-0042 in part on whether a release publishes the
  chart and how a consumer pins it
- [0184](./adr/0184-a-connected-cluster-is-a-machine-identity-that-registers-once-with-a-one-time-token-and-a-key-it-generates.md)
  — a connected cluster is a machine identity,
  `grn:<org>/iam/cluster/<id>`, that registers once by spending a
  one-time token with a key it generated, so its private key never
  leaves the cluster; it then exchanges `private_key_jwt` assertions,
  rotates its key under its current key's signature, and is revoked by
  its organization; accepted, the record built (#2045), registration,
  the exchange and rotation built (#2046); supersedes 0117 in part, item
  2's one-time token, for a connected cluster only; decisions 1, 2 and
  9 superseded by 0192, the record becoming an app's instance
- [0185](./adr/0185-every-cluster-garam-reaches-aurora-included-connects-by-the-connector-and-its-one-time-token.md)
  — every cluster garam reaches, aurora's included, connects by the
  connector and its one-time registration token, and garam issues no
  PEM for a cluster; accepted, unbuilt (#2054); amends 0184 by
  reference, its "a user's own cluster" read as any cluster garam
  reaches; 0192 reads "every cluster garam reaches" as every
  connector, each an instance of the `garam-bot-connector` app
- [0186](./adr/0186-the-cluster-connection-routes-are-served-from-the-interfaces-own-specification-vendored-at-a-pinned-commit.md)
  — the paths under `/cluster-connection/v1alpha1/` are served on the
  machine listener from the interface's specification, vendored
  at a pinned commit and, since #2577, read in place from
  `bot/api/cluster-connection/` with the pin and `check-vendor` gone;
  accepted, built (#2046); supersedes 0019 in part, for those paths
  only; superseded by 0196 from #2133
- [0187](./adr/0187-a-declaration-placed-on-a-cluster-is-written-under-iam-cluster-declare-into-a-log-per-record-the-connector-long-polls.md)
  — a declaration placed on a connected cluster is written under
  `iam:cluster.declare`, held by the owner and the administrator, into
  a log per record at positions drawn one at a time; changes are kept
  30 days behind a recorded purge point, an identifier names one
  declaration once across every record, DECL-7 to DECL-9 are refused
  at the write, and a write wakes the connector's long poll through
  Postgres; accepted, built (#2048); amends 0184 decision 9, adding an
  action to its list; decision 1 superseded by 0192's `iam:bot.place`
- [0188](./adr/0188-garam-keeps-a-connected-clusters-latest-report-as-untrusted-display-data-and-its-last-contact-from-its-token.md)
  — a connected cluster's latest report is kept, one per record,
  the one accepted last since 0386, with what names a declaration
  not placed on the record dropped and every spec, status and message
  kept as display data; `lastContactAt` is written as the cluster's
  token resolves, at most once a second; a report is bounded at 4 MiB
  and 120 a minute; a declaration of a name the report shows
  cluster-owned is refused 409; accepted, built (#2050); superseded in
  part by 0386
- [0189](./adr/0189-a-bot-garam-declares-is-an-iam-principal-whose-connector-exchanges-for-its-token-and-one-cedar-policy-decides-what-it-may-do.md)
  — a bot garam declares is `grn:<org>/iam/bot/<declaration id>`,
  sharing that identifier space with the bot records ADR-0179
  renames; its connector obtains its token by an RFC 8693 exchange
  with itself as the actor, opaque, at most an hour and only for a
  bot a live declaration places there; tools, model providers and
  workspaces are `iam` resources; one Cedar policy, from
  `spec.permissions`, decides at garam and at the place; tools are
  MCP in three auth modes with no Connection resource; static keys
  are sealed to the place; a bot declared at its place has no garam
  identity; accepted, partly built: the token exchange and the shared
  identifier space (#2049); decision 2's actor superseded in part by
  0192, an instance whose installation holds `iam:bot.host`
- [0190](./adr/0190-ai-gateway-is-an-interface-deployable-at-garam-or-in-the-organizations-own-environment-and-a-session-has-one-brain.md)
  — ai-gateway is an interface, garam-bot's interface 5, deployable
  at `ai.garam.sh` or in an organization's environment; a model call
  carries a JWT bound to the gateway's audience, exchanged from the
  bot's token; a session has one brain and every other capability is
  an MCP tool; BYOK at every deployment; accepted, not built (#2027);
  supersedes 0126 in part and decides 0180's decision 3; decision 2
  superseded in part by 0195, on the token at a gateway outside
  `ai.garam.sh`
- [0191](./adr/0191-every-token-garam-issues-to-a-bots-process-is-bound-to-that-processs-key-by-dpop.md)
  — every token garam issues to a bot's process is a DPoP token
  (RFC 9449) bound to an ES256 key the process made and never lets
  out, kept as `cnf.jkt`; a proof is used once, its `jti` spent in
  Postgres once the request authenticated, and the token endpoint
  always requires garam's nonce, one per five-minute period kept in
  Postgres; a resource server refuses a bound token
  presented as `Bearer` and one whose proof is not by its key;
  accepted, built in part (#2078: the exchange, the store and the
  resource-side verification, which the bot's mailbox reaches, #2075;
  model and tool tokens with #2027)
- [0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)
  — every system that connects to garam is an app, registered by the
  platform or by an organization, private or, after the platform's
  review, public; an organization's owner installs it over the whole
  organization or chosen projects, writing its requested single
  existing actions, none that grants or changes membership, roles,
  policies or the organization, as `permit`s on
  `grn:<org>/iam/installation/<slug>`; each running copy
  is `grn:<org>/iam/instance/<id>`, registered with a one-time token
  and a key it generated, its kind opaque; an app key authenticates an
  installation, and reaches the issuer's paths as a service principal
  does; instances, delivery (pull, or a webhook signed as
  `garam-event+jwt` to a public address) and bot hosting are app
  settings, and no path branches on the app; `iam:cluster.*`
  becomes `iam:app.*`, `iam:installation.*` and `iam:instance.*`, and
  placing a bot `iam:bot.place`; accepted, built in part (#2081: the
  core, the connector seeded, the record of a cluster an instance;
  #2082: the bot domain, `iam:bot.place` and `iam:bot.host`);
  supersedes in part 0184 (decisions 1, 2 and 9), 0187 (decision 1),
  0129 (decision 1's principal and decision 5's three operations) and
  0189 (decision 2's actor), and reads 0185's "every cluster" as every
  connector; decision 6's manifest check and its list and decision 10's
  "last contact" superseded by 0193; decision 5's app key, for a
  platform app running inside our servers, superseded by 0337
- [0193](./adr/0193-the-floor-is-held-in-an-apps-requested-set-and-not-in-the-schema-and-an-instances-last-contact-stays-the-app-systems.md)
  — the floor of ADR-0192 decision 6 is held where an app's requested
  actions are checked, refusing an action of it whatever principals
  it lists, and not by a manifest check, so `iam:bot.host` lists the
  installation it is granted to; the floor adds the bot lifecycle
  actions, and an action open to an installation and its instances is
  on the floor or a reviewed list; an instance's last contact stays the
  app system's; accepted, built (#2082); supersedes 0192 in part
  (decision 6's manifest check and its list, and decision 10's "last
  contact")
- [0194](./adr/0194-a-bots-process-long-polls-the-messages-addressed-to-its-grn-with-its-own-token-and-acknowledges-each-by-its-next-polls-cursor.md)
  — a message to a bot is a message of the queue addressed to its
  GRN; the bot's process long-polls `pollBotMailbox` with its own
  DPoP-bound token, for its own mailbox alone, and the next poll's
  cursor acknowledges; each poll hands out again what was claimed
  under its token's key and not acknowledged before any later
  message, and leaves another key's claim to its lease; a replica
  holds two of a bot's polls at once and 300 a minute; the route
  holds ADR-0191 decision 6; amended by 0491; accepted, built (#2075)
- [0195](./adr/0195-a-places-model-gateway-issues-its-own-token-and-adr-0190s-exchange-stays-the-form-at-ai-garam-sh.md)
  — a model gateway at the place issues its own model token to its
  place's issuer, through interface 5's issue surface, and garam
  neither issues nor verifies it; at `ai.garam.sh` the token stays
  0190's exchange; what a token is lives in interface 5's TOKEN-1;
  accepted, not built (garam-bot#1211); supersedes 0190 decision 2 in
  part
- [0196](./adr/0196-garams-connectors-are-the-module-connector-tagged-and-released-on-their-own-and-interface-4-is-garams-lib-cluster-connection.md)
  — garam's connectors for a cluster and a PC are the module
  `connector/`, tagged `connector/vX.Y.Z` and released by
  `connector-release.yml` apart from garam; interface 4 is garam's
  library `lib/cluster-connection/`, authoritative and no longer
  vendored; the connector pins garam-bot's `api` module and
  `garam-bot` chart; the pair of garam-bot ADR 0051; accepted, not
  built (#2132, #2133, #2134); supersedes 0186 from #2133
- [0197](./adr/0197-garam-reads-a-bots-available-condition-from-its-places-report-ages-it-by-its-own-clock-and-answers-it-with-a-watch.md)
  — garam reads one condition `Available` of a Bot and
  `connector.contactInterval` from a place's report and ages them by
  its own clock, in REP-11's order; it judges on each report, each read
  and every 30 seconds, keeps a row only where status or reason
  changed, and answers a long poll over its version; a person under
  `iam:bot.read` and a bot of the organization read; accepted, built
  (#2129); stands beside 0188 decision 3; superseded in part by 0411
  (decision 6, where a bot is the caller)
- [0199](./adr/0199-a-pin-of-garams-server-root-survives-the-roots-renewal-when-the-renewal-keeps-the-key-and-a-new-key-is-a-replacement.md)
  — a renewal of garam's server root keeps its key and subject, so
  every pin survives it while the earlier certificate is valid; a
  connector's root file may hold several certificates, read per
  verification, and learns a renewed root from its deployment alone;
  a new key is a replacement and a re-pin; accepted, built for the
  documents only (garam-bot#1207 builds the connector's side)
- [0200](./adr/0200-the-machine-listener-reads-a-clients-address-from-a-proxy-protocol-header-only-from-configured-proxies-and-labels-an-exchange-by-the-subject-it-issued-to.md)
  — the machine listener reads a client's address from a PROXY protocol
  header only from peers in `GARAM_MACHINE_TRUSTED_PROXIES`, and reads
  no forwarded HTTP header; the token exchange counter carries
  `client_id`, the subject it issued to; the leaf's names are
  `cluster/key-material.sh`'s `--machine-host` and `--public-name`;
  accepted (#2088)
- [0201](./adr/0201-garam-records-a-membership-change-in-the-change-itself-and-reads-send-and-change-events-through-two-routes-on-iam-audit-read.md)
  — an organization's creation and each member added, removed or
  given another role is an `audit_change_events` row written by a
  trigger in the change's own transaction, with no actor, and gone
  with its organization; `listSendEvents` and `listChangeEvents` read
  the platform's send and change events on `iam:audit.read`, which the
  policy service decides; the policy service's records going with
  their organization is built (ADR-0148's trigger); accepted, built
  (#2098); superseded in part by 0422
- [0202](./adr/0202-the-desktop-app-is-a-wails-application-in-garam-desktop-with-a-go-core-and-two-clients-that-never-meet.md)
  — the desktop app is `garam-desktop/`, a Wails v3 application with a
  Go core: its two paths, the daemon's interface 12 and garam's public
  API, are packages that import neither each other nor the other's
  module; it holds no bot's token; it requires interface 12
  `v1alpha1` 0.1, superseded in part by 0211, and the garam release of
  its own tag; `.deb`, `.rpm`
  and AppImage, no updater of its own, its artifact list superseded by
  0216; its packages' dependency on the
  daemon's and the connector's superseded by 0212; accepted, partly
  built (#2128)
- [0203](./adr/0203-the-agent-to-bot-rename-rewrites-stored-grns-and-keeps-old-names-only-where-another-repository-reads-them.md)
  — stored `iam/agent` GRNs and policy text are rewritten to `bot`, not
  aliased; actions are renamed, `iam:agent.read` merging into
  `iam:bot.read`; `agent` merges into the `bot` package; only the
  machine routes and the token lifetime setting keep deprecated
  aliases; token prefixes and `Garam-Execution` stay; accepted
  (#2156), built by #2159 to #2161; decision 5 superseded by 0330
- [0204](./adr/0204-the-console-menu-is-home-projects-bots-and-people-and-teams-and-the-rest-sits-in-organization-settings.md)
  — the sidebar is Home, Projects, Bots and People & teams, and
  Organization settings holds Places, Apps, Permissions, App access
  and Audit log; Places lists clusters, PCs and app instances as one
  and replaces the operators and hosts addresses; supersedes 0116 in
  part; its sidebar is superseded by 0224
- [0205](./adr/0205-a-bot-acknowledges-its-last-message-by-a-call-of-its-own-that-claims-nothing.md)
  — `ackBotMailbox` completes the message a bot's cursor names and
  claims nothing, under the poll's token and proof, answering 204 again
  when repeated; it counts against the poll's rate bound and takes no
  held slot; the next poll's cursor still acknowledges; accepted, built
  (#2185); stands beside 0194
- [0206](./adr/0206-codehub-asks-to-run-release-and-delete-a-repository-and-to-delete-its-organization.md)
  — codehub asks `codehub:repo.run`, `repo.release` and
  `repo.delete`, which covers a restore, each of a whole repository and
  held by owners and administrators, and `org.delete` on `Iam::Org`,
  held by owners alone; accepted, built in the policy service and the
  platform's role table; supersedes nothing
- [0207](./adr/0207-where-an-app-runs-is-the-platforms-configuration-read-through-each-installation.md)
  — a platform app's server URL and audience are the platform's
  configuration, registered in each organization whose installation of
  the app is not revoked; no table and no per-organization write;
  accepted, built in part (#2190)
- [0208](./adr/0208-a-platform-apps-public-keys-are-read-from-the-jwks-url-it-publishes-and-the-keys-file-stays-for-an-app-with-none.md)
  — a platform app's public keys are read from the https JWKS URL set
  for its slug, cached at most an hour; the keys file stays for a slug
  with none (#2061)
- [0209](./adr/0209-a-bots-token-for-an-apps-deployment-is-an-unbound-jwt-of-garams-issuer.md)
  — a bot's process exchanges its bot token, with a proof of its key,
  for a JWT of a registered deployment's audience that its declaration
  names, living at most an hour and bound to no key; accepted, built
  (#2189); supersedes ADR-0191 decision 1 and ADR-0141 decisions 3, 5
  and 6 in part; superseded by 0362
- [0210](./adr/0210-the-host-connector-starts-the-module-connector-before-the-import-on-garam-bots-cluster-connection-release.md)
  — the host connector starts `connector/` before the import, on
  garam-bot's released interface 4; accepted, built in part (#2207);
  supersedes ADR-0196 in part
- [0211](./adr/0211-the-desktop-app-requires-interface-12-0-1-or-later-and-0-2-to-stop-a-bot-after-its-task.md)
  — the desktop app requires interface 12 `v1alpha1` 0.1 or later
  within major 0, and 0.2 to stop a bot after its current task;
  supersedes ADR-0202 decision 7's interface 12 bullet; accepted, built
- [0212](./adr/0212-the-desktop-packages-recommend-the-daemons-and-the-connectors-packages-and-do-not-depend-on-them.md)
  — the desktop app's `.deb` and `.rpm` recommend the daemon's and the
  connector's packages and depend on neither, as the connector's
  recommends the daemon's; the Arch package names them as optdepends
  (0216); supersedes that sentence of ADR-0202
  decision 8; accepted, built (#2207)
- [0213](./adr/0213-the-host-connector-serves-bot-tokens-on-one-loopback-address-under-a-root-it-makes-per-start-for-the-audience-garam-connector.md)
  — the host connector serves interface 6 on one loopback address under
  a root it makes per start, for the audience `garam-connector`;
  accepted, built (#2207)
- [0214](./adr/0214-the-token-endpoint-is-also-accepted-and-answered-under-the-machine-issuer.md)
  — the token endpoint also takes `aud`, DPoP `htu` and a rotation's
  `aud` under the machine issuer, and a registration answers the
  issuer's token URL where its host differs from the configured one's;
  supersedes ADR-0102's one accepted `aud`; accepted, built (#2226)
- [0215](./adr/0215-cowork-is-members-documents-and-mentions-and-a-mention-is-the-only-call.md)
  — cowork is members, documents and mentions: teams with one lead,
  pages extended into documents, the mention as the only call with a
  receipt and a work record, a bot's token on `/mcp`, and channels and
  tasks migrated; accepted, not yet built; supersedes 0127 and 0128 in
  part; superseded by 0245
- [0216](./adr/0216-the-desktop-apps-linux-artifacts-include-an-arch-package.md)
  — the desktop app's Linux artifacts include an Arch package, a
  `.pkg.tar.zst` built beside the `.deb`, the `.rpm` and the AppImage,
  with the daemon's and the connector's packages as optdepends and an
  epoch of 0 so a prerelease orders before its release; supersedes
  ADR-0202 decision 8's artifact list; accepted, built (#2246)
- [0217](./adr/0217-one-garam-package-carries-the-desktop-app-the-connector-and-the-daemon.md)
  — one `garam` package carries the desktop app, the host connector and
  the daemon, built by one target from the daemon's in-tree `bot/` build
  (ADR-0218), and enables and starts both services on install; the three
  separate packages stay for headless installs and ADR-0212 governs
  them; the bundle replaces and conflicts with them; accepted, built
  (#2235)
- [0218](./adr/0218-garam-absorbs-garam-bot-under-bot-and-the-daemon-boundary-becomes-a-module-boundary.md)
  — garam-bot merges into garam under `bot/` with its history, its
  modules take `github.com/garamsh/garam/bot` paths, and the daemon's
  API boundary becomes a module boundary (code under `bot/` imports no
  garam package outside it, and garam imports `bot/api` alone); the two
  CI domains and release tag namespaces stay apart; accepted, built
  (sauce 2026-12-08)
- [0219](./adr/0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  — the first release is a local hub in the desktop core (Go, SQLite)
  that treats bots and the owner as one participant type: chat, mail
  and a permission check, products, personal connectors, automations
  and documents; supersedes ADR-0202 decision 6 in part; decisions 1
  and 16 superseded in part by 0222 and decision 18 by 0228; accepted,
  not yet built
- [0220](./adr/0220-a-bots-work-runs-on-the-host-in-an-os-sandbox-by-default-and-a-container-or-a-microvm-is-a-choice.md)
  — a bot's work at a PC runs on the host inside an OS sandbox by
  default (bubblewrap with Landlock on Linux, writing only in its work
  folder, its network through an allow-list proxy); a container or a
  microVM is a choice, the daemon holds the default and each bot can
  override it, and an unsandboxed host only in developer mode; amends
  bot ADRs 0034, 0039, 0055 and 0056 and ADR-0219; accepted, not yet
  built
- [0221](./adr/0221-a-documents-html-is-kept-to-an-allowlist-in-the-core-and-shown-in-a-frame-sandboxed-of-everything.md)
  — a document's `md` is rendered and its HTML kept to an allowlist in
  the desktop core (goldmark, bluemonday: no script, handler, sheet,
  form, frame or URL but a `data:` image), and the page shows it only
  in a frame `sandbox=""` from `srcdoc` under a policy that loads and
  runs nothing; accepted, built
- [0222](./adr/0222-a-personal-connector-signs-in-with-the-device-flow-of-a-client-garamsh-registers-and-keeps-its-refresh-token-in-the-keyring.md)
  — a personal connector of a service is signed in to with OAuth's
  device flow through a public client the garamsh organization
  registers (GitHub's OAuth App "Garam Desktop" first), with no
  listener; its refresh token is kept in the keyring and a refused
  token is refreshed once; supersedes ADR-0219 decisions 16 and 1 in
  part; accepted, built
- [0223](./adr/0223-a-bot-lists-the-tools-of-each-connector-it-was-given-under-the-connectors-name-and-the-hub-checks-every-call.md)
  — a bot's tool list holds, after the hub's own, the tools of each
  connector the owner gave it, named after the connector and kept
  current within 2 seconds of a grant; the hub checks every call as the
  bot the daemon names, and a bot asks for a connector it lacks with a
  tool; accepted, built (#2386)
- [0224](./adr/0224-the-console-sidebar-is-chat-documents-and-bots-and-settings-holds-the-rest.md)
  — the console's sidebar is Chat, Documents and Bots, arranged by the
  reader, over Starred bots, Settings and the account; Settings holds
  every other section in one list; supersedes 0204 in part; accepted,
  built (#2460); its Chat and Documents entries are superseded by 0245
  and its sidebar by 0260
- [0225](./adr/0225-a-pc-joins-an-organization-as-a-record-of-its-hub-and-shows-it-one-representative-bot.md)
  — a PC joins an organization of the signed-in garam.sh account as one
  row of its hub, which stays this PC's: a representative bot (the
  owner's choice, else the first assistant, else the first bot), the
  bots registered with it ("published" in the ADR's own words, read as
  "registered" since 0249), and the current organization the core
  keeps; leaving forgets the row and keeps the PC's bots and documents;
  amends ADR-0219 decision 3 in part; accepted, built in part (#2481;
  the organization's mail to the representative is #2501)
- [0226](./adr/0226-a-bot-runs-on-the-engine-its-owner-picks-from-the-desktop-cores-catalog-and-a-change-of-engine-carries-the-conversation-by-a-hand-off-file.md)
  — the desktop core holds the catalog of engines a bot runs on (Claude
  Code, Codex, opencode, Google Antigravity, pi), each with its program,
  whether `PATH` holds it, its sign-in and its hosts; a bot keeps its
  engine and declares it as `spec.agent.harness`, a change replaces the
  harness after the current task and keeps the SOUL and home, and each
  conversation moves by a hand-off file the bot keeps; amends ADR-0219;
  accepted, built (#2476)
- [0227](./adr/0227-a-desktop-secret-is-a-keyring-value-with-its-sites-and-a-bot-sends-with-it-through-the-hub-or-is-given-it-as-an-unprotected-environment-variable.md)
  — a desktop secret is a name and its sites in `hub.db` and a value in
  the keyring alone; a bot given it (`secret.use`) sends with it
  through the hub's `send_with_secret`, to its sites only, never
  seeing the value, or is given it as an environment variable listed
  as not protected; narrows ADR-0036; accepted, built (#2478)
- [0228](./adr/0228-a-documents-yjs-state-lives-in-the-hubs-database-and-a-bot-edits-through-the-hubs-tools-over-the-version-it-read.md)
  — a desktop document's content is a Yjs `Y.Text` kept in `hub.db`
  and merged through Yjs in goja, edited live by the page; a bot writes
  through the hub's tools over the version it read, merged strictly
  into what came after; every change is a version that can be undone,
  a folder's rules say who edits and who only suggests, and
  suggestions and draft copies are merged the same way; supersedes
  ADR-0219 decision 18 in part; accepted, built (#2479)
- [0229](./adr/0229-a-canvas-is-a-document-of-pages-and-excalidraw-element-lines-that-the-hub-reads-draws-as-svg-and-keeps-within-limits.md)
  — a canvas is a document in format `canvas`: pages and Excalidraw
  element lines in the one `Y.Text`, refused when they do not read or
  pass 32 pages, 1000 elements a page or 16 KiB a line, drawn by the hub
  as SVG a page and read and exported by a bot's `read_canvas` and
  `export_canvas_page`; adds a format to 0228; accepted, built (#2480)
- [0230](./adr/0230-a-bot-has-a-default-conversation-and-topic-conversations-that-each-keep-their-own-messages-and-hand-off-while-soul-and-memory-stay-the-bots.md)
  — a bot has a default conversation and topic conversations, each a
  thread of the owner's chat with its own messages, hand-off and task
  input, while SOUL and memory stay the bot's; the owner opens, lists,
  retitles and closes topics and a bot's `send_chat` names the one it
  answers; superseded by 0265 (#2487)
- [0234](./adr/0234-a-product-belongs-to-the-organization-it-was-made-in-and-carries-the-promotion-its-manager-publishes-in-the-store.md)
  — a product belongs to the organization current when it was made and
  never moves, is listed only for the current organization (none for
  this PC only) and opened in any joined one, is kept and hidden after
  the PC leaves it, and carries a promotion (title, short intro,
  introduction, cover image up to 512 KiB) its manager publishes and
  unpublishes for the Store; replaces ADR-0219 decision 14's local
  scope for products; accepted, built (#2482)
- [0236](./adr/0236-an-order-on-a-published-product-is-an-item-at-its-first-process-and-is-delivered-to-its-orderer-when-the-item-is-done.md)
  — an order on a published product is a record beside an item at the
  product's first process, moves by the existing rules and is delivered
  to its orderer, a participant of this PC, as the item's content kept
  when it is first read done; accepted, built (#2483)
- [0237](./adr/0237-the-default-bot-cluster-counts-an-organizations-bot-hours-at-the-bot-token-exchange-and-stops-it-at-a-limit-the-deployment-configures.md)
  — the default bot cluster counts an organization's bot-hours at the
  bot-token exchange of a metered instance, by calendar month in UTC,
  against a limit the deployment configures with an organization's own
  over it; at the limit the exchange is refused and that organization's
  metered tokens revoked, and warning, limit and stopped notices are
  kept once a month and read through `getBotUsage`; superseded by
  0326, removed (#2484, #2997)
- [0231](./adr/0231-releases-are-published-on-garam-sh-from-a-release-storage-that-ci-writes-and-the-site-lists.md)
  — releases are published on garam.sh: a release tag uploads the
  `garam` packages to a release storage and rewrites its `index.json`,
  the site lists it at `/releases` and `/download` with the signing
  key's fingerprint, and packages declare the license `Proprietary`;
  accepted, built (#2486)
- [0242](./adr/0242-a-release-upload-sends-a-large-file-as-multipart-and-marks-each-object-with-its-cache-lifetime.md)
  — the release upload sends a large file as multipart instead of
  refusing it, marks versioned files immutable and `index.json` with a
  one-minute lifetime, and uses a key that puts under `garam/` and
  cannot list or delete; supersedes 0231 decision 2 in part; accepted,
  built (#2554)
- [0305](./adr/0305-the-release-storage-s3-endpoint-bucket-and-public-address-are-repository-variables-and-the-workflow-writes-none.md)
  — the release storage's endpoint, bucket and public address are the
  repository variables `RELEASES_ENDPOINT`, `RELEASES_BUCKET` and
  `RELEASES_PUBLIC`, and `release.yml` writes none; accepted, built
- [0232](./adr/0232-images-and-charts-are-published-to-the-oci-registry-the-deployment-configures-and-no-address-or-cloud-account-is-written-in-the-repository.md)
  — images and charts are published to the OCI registry the variable
  `OCI_REGISTRY` and the secrets `OCI_REGISTRY_USERNAME` and
  `OCI_REGISTRY_PASSWORD` name, from jobs in the `releases`
  environment, and no registry address or cloud account is written in
  the repository; supersedes the ECR clauses of 0039 and 0093;
  accepted (#2559)
- [0233](./adr/0233-the-app-shows-a-bots-memory-and-changes-or-forgets-one-line-of-it-through-the-daemon-which-writes-the-file-the-bot-reads-next.md)
  — the app reads a bot's memory and asks the daemon to change or drop
  one line of it, which the daemon writes in the bot's home for its next
  task; the hub writes nothing in the volume; amends 0219 decision 6 in
  part; accepted, backend built (#2489)
- [0235](./adr/0235-apple-is-a-provider-whose-form-post-callback-continues-as-the-get-callback-and-whose-subjects-are-its-own.md)
  — Sign in with Apple is a `Provider` signing an ES256 client secret
  per exchange with the team's key, read from an owner-only file, and
  checking the ID token's nonce derived from the PKCE verifier; its
  form-post callback answers 303 to the `GET` callback, which carries
  the `SameSite=Lax` cookies, with the posted name in a cookie bound to
  the state; its subjects are `apple-` and a hash of Apple's, which no
  other provider may assert; accepted, built (#2515)
- [0238](./adr/0238-a-canvas-keeps-the-bytes-of-its-images-in-the-hubs-database-and-the-hub-draws-them-as-data-images.md)
  — a canvas's images are rows of `canvas_images` in `hub.db` (png, jpeg,
  gif, webp; 2 MiB an image, 32 and 16 MiB a canvas), put by whoever edits
  it and drawn by the hub as `data:` images in its SVG; amends 0229;
  accepted, built (#2544)
- [0239](./adr/0239-the-first-account-of-an-empty-database-is-made-by-garam-bootstrap-owner.md)
  — the first account of an empty database is a password account that
  owns a new organization, made by `garam bootstrap-owner`, which refuses
  a database that holds a user; accepted, built (#2101)
- [0240](./adr/0240-the-chart-turns-the-policy-feed-on-after-every-install-and-upgrade-and-garam-policy-feed-status-reads-it.md)
  — the chart runs `garam policy-feed ensure` as a post-install and
  post-upgrade hook, so the feed is on after install, upgrade and
  restore, and `status` reads it; refines 0140 §10; accepted, built
  (#2198)
- [0241](./adr/0241-an-organization-changes-its-members-by-role-change-removal-leave-and-ownership-transfer-and-always-keeps-an-owner.md)
  — members are changed by role change, removal, leave and ownership
  transfer under the actions an administrator and an owner already hold;
  removal takes the member's group and project rows of the org; an
  organization keeps an owner (409 `last_owner`), counted under a lock
  on the org row; accepted, built (#1718); superseded in part by ADR-0436
  (what changing or removing a member asks)
- [0243](./adr/0243-an-agent-records-when-each-reported-state-began-and-its-changes-of-state-in-the-database.md)
  — a bot's `provisioning_since` and `runtime_since` and an
  `bot_events` table are kept by a trigger on `bots` and move only
  when a state changes; `listBotEvents` answers the latest, newest
  first; accepted, built (#2206)
- [0244](./adr/0244-an-agents-event-history-is-kept-to-its-newest-hundred-and-stamped-by-the-database-clock.md)
  — the trigger of 0243 stamps a change with the database's clock, not
  the writer's `updated_at`, and keeps a bot's newest 100 events;
  refines 0243 items 1 and 5; accepted, built (#2206)
- [0245](./adr/0245-cowork-is-removed-and-documents-chat-and-mail-take-its-role.md)
  — cowork is removed from the repository and Documents, chat and mail
  take its role: the site hands a sign-in to the console alone, the
  policy service serves `iam` and `codehub`, the console menu is Bots
  and Settings, and `garam` carries no cowork command; supersedes 0127,
  0128, 0129, 0139, 0166 and 0215, and 0133, 0135 and 0224 in part;
  accepted, built (#2655)
- [0246](./adr/0246-every-organization-has-a-default-cluster-instance-of-a-platform-app-of-its-own-that-one-connector-run-by-garam-serves.md)
  — every organization has a default-cluster instance of a platform app of
  its own, installed automatically with a fixed hosting policy and
  metered, that the organization places bots on and cannot manage; one connector run by
  garam registers a key per instance through an operator the deployment
  names and applies each organization in a namespace under a quota, with a bot,
  its engine and tools in one mvmd microVM whose egress reaches the
  internet and garam alone; accepted, not built (#2502); decision 8, the
  quota's cap and the egress rates are superseded by 0247
- [0247](./adr/0247-the-default-cluster-runs-on-plan-settings-keeps-the-home-ip-and-the-hosts-clean-and-holds-an-organizations-ai-key-sealed-for-its-gateway.md)
  — the default cluster runs on plan settings (concurrent bots, run
  time, machine size, a cluster cap of 6 machines), limits each
  machine's egress to keep the home IP clean, runs none of our
  services on the mvmd hosts, and holds an organization's AI key sealed
  by garam for its cluster's gateway, which garam can never open;
  supersedes 0246 decision 8 and in part decisions 5 and 6; accepted,
  not built (#2502, #2595, #2715); its "not protected" label is
  amended by bot ADR 0077 to three where-it-lives labels
- [0307](./adr/0307-the-platform-seals-an-organizations-model-key-for-a-garam-run-clusters-gateway-and-the-default-cluster-connector-binds-each-bot-to-its-own-organizations-key.md)
  — `serve api` seals an organization's model key with the one gateway
  key it trusts for a garam-run cluster and puts it in that cluster's
  Machine API as garam's caller, with its `llm` field, under a binding
  digested from the organization and the name, keeping only the sealed
  value; a Bot names its key in `agent.accounts`, the platform refuses
  another organization's key or a model it does not allow, and the
  default-cluster connector annotates the Bot with its own
  organization's binding and the engine's gateway variables; extends
  0247; accepted, its model-key path superseded by garam ADR-0341, under
  which keys are registered on the organization's cluster and garam
  knows each route by name and state (#2715)
- [0312](./adr/0312-the-default-cluster-manager-binds-a-bots-machine-to-its-organizations-model-key-under-a-token-it-draws-for-that-machine-and-leaves-the-gateway-address-to-the-runtime-inside.md)
  — the default-cluster connector also names the model API's host, and
  the manager binds a Bot's machine to its organization's model key
  under a token it draws once for that machine, with the host on its
  gateway hosts and the engine's variables in its environment, leaving
  the gateway address to the runtime inside; amends 0307 decision 5;
  accepted, its model-key path superseded by garam ADR-0341 (#2701,
  #2715)
- [0248](./adr/0248-the-policy-service-decides-what-a-bot-does-on-its-pc-with-the-bot-as-principal-and-the-thing-it-does-it-on-as-context.md)
  — the policy service decides `bot.tool-call`, `bot.site-reach` and
  `bot.secret-use` with the bot as principal and resource and the tool,
  site or secret as context, a system permit as the default an
  organization's forbid narrows, and `checkBotPermissions` asks them in
  one batch for a person who may read bots; accepted, built (#2760)
- [0249](./adr/0249-a-personal-bot-is-registered-with-an-organization-the-way-a-person-joins-it-and-its-owner-can-end-the-registration.md)
  — a personal bot is registered with an organization, not published to
  it; its owner ends the registration from the bot's screen and keeps
  the bot and its memory; the app shows the owner beside each
  registered bot; garam's own registered-bot model is 0251's, which
  also amends decisions 1, 2 and 4; amends 0225 in wording; accepted,
  built in part (#2765)
- [0250](./adr/0250-a-person-has-a-default-cluster-instance-of-their-own-in-a-namespace-user-id-under-the-same-plan-table.md)
  — a person has a default-cluster instance of their own, written on
  their first placement and owned through the person, their bots in a
  namespace of their own under the plan table's personal plan; amends
  0246 and 0247 where they say only organizations hold one; superseded
  by 0323, and removed (#2988)
- [0251](./adr/0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md)
  — a registered personal bot is a SOUL its owner hands an organization
  by a handshake (requested, invited, active, ended) and nothing else
  of it; no single representative; accepting is `iam:bot.register`; it
  records where it runs and its isolation, shown and never refusing;
  mail reaches an active registration only and the owner cannot read
  its mailbox from garam.sh; ending keeps the record and its mail;
  amends 0225 decisions 1, 3 and 7 and 0249 decisions 1, 2 and 4;
  amended by 0388 (bots mail bots);
  accepted, built in part: the platform model and routes (#2501
  part 1)
- [0252](./adr/0252-the-desktop-places-a-personal-bot-on-the-default-cluster-through-the-me-route-and-says-what-a-cluster-cannot-host.md)
  — the desktop places a personal bot on the default cluster from the
  bot's screen, writing the Bot object in the person's namespace with
  who the bot is and its bot and hosts, leaving out and saying what a
  cluster cannot host (the hub, PC-served tools, secrets, services,
  harness accounts, the home workspace), the bot of this PC unchanged;
  superseded by 0323 (#2989)
- [0253](./adr/0253-a-bot-reaches-no-other-principals-workspace-by-path-in-any-workspace-kind-and-what-the-pc-cannot-close-is-shown-on-its-status.md)
  — a bot reaches no other principal's workspace by path in any
  workspace kind: the host sandbox refuses a read-only path or socket
  directory over other bots' folders, and the isolation value (shared
  kernel, developer mode) is derived for the bot's status; adds to 0250;
  accepted (#2778; display #2779, owner's access #2781)
- [0254](./adr/0254-a-person-registers-a-cluster-of-their-own-as-a-person-owned-connector-installation-and-places-a-personal-bot-on-it.md)
  — a person registers a cluster of their own by installing
  `garam-bot-connector` for themselves, makes its instances and places
  a personal bot on one in any namespace, decided by the person with no
  policy asked, so only an app that requests no action; adds to 0250;
  superseded by 0323, and removed (#2988)
- [0255](./adr/0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md)
  — a registered bot reads, takes and answers its mail with a credential
  of its own (`garam_rbt_`, garam keeps its hash, the owner collects it
  once after acceptance), refused to every session, ended with the
  registration and with its registrant, a rotation written to the trace the organization reads; the desktop writes who opened
  the bot's mailbox or chat with it and an administrator reads it;
  completes 0251 decisions 9 and 12; accepted (#2775; desktop #2776,
  #2781)
- [0256](./adr/0256-platform-web-takes-its-language-from-one-cookie-then-the-browser-and-words-its-screens-from-one-catalogue.md)
  — platform-web takes its language from the `garam-locale` cookie, then
  `Accept-Language`, then English, and words its screens from one
  catalogue of English and Korean keys in the desktop's style; the
  account menu sets the cookie; the registered-bot screens are the first
  words in it; accepted, amended by 0474, built in part (#2779; the rest
  of the console is #2793)
- [0257](./adr/0257-an-organization-asks-a-member-to-create-a-bot-and-an-acceptance-creates-it-as-the-organizations-own-agent.md)
  — an organization asks a member to create a bot with a SOUL it
  writes once; the member reads it and accepts or refuses; accepting
  creates the bot as a bot of the organization in the transaction
  that records it, kept when the member leaves and listed as the
  organization's; asking is `iam:bot.request`; superseded by garam
  ADR-0335, and migration 000146 drops its table
- [0315](./adr/0315-a-members-acceptance-of-a-bot-request-approves-their-pc-as-its-host-and-leaving-the-organization-revokes-it.md)
  — a member's acceptance of a bot request is the approval of their own
  PC as the bot's host, read again under the membership's lock on every
  enrollment; removing the member revokes their hosts and the bot stays
  the organization's with no host; the supervisor carries its isolation;
  a stop keeps the supervisor and giving back revokes it; superseded by
  garam ADR-0335
- [0258](./adr/0258-a-registered-bot-is-a-second-local-bot-seeded-with-the-soul-alone-and-a-local-rule-table-writes-every-cross-bot-open.md)
  — accepting a registration makes a second local bot seeded with the
  SOUL alone, its credential in the keyring and its mail carried every
  30 seconds; a joined organization is shown no bot by default (narrows
  0225); one local rule table for the owner, a personal bot and a
  registered bot, and every open of another bot is written locally and
  told to the organization, coalesced in five minutes; accepted (#2776,
  #2781)
- [0259](./adr/0259-the-policy-service-decides-for-the-bot-registered-with-an-organization-and-no-other.md)
  — `permission-checks` answers for a bot the organization declares or
  for one registered with it and active, by the registration's slug; a
  waiting or ended registration and a personal bot are 404; amends 0248
  (#2777)
- [0260](./adr/0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
  — the console shell is a 64 pixel rail of organization badges and the
  account, and a list column that opens on the organization's menu
  (Bots, People, Admin for administrators) and drills into the entry
  chosen; the resizable sidebar, the reorderable menu and the stars go;
  supersedes 0224 in part; accepted (#2809); its rail and drill-down are
  superseded by 0355
- [0261](./adr/0261-the-desktop-shell-is-a-rail-of-spaces-a-drill-down-list-column-a-tab-bar-and-a-floating-chat-dock.md)
  — the desktop shell is a rail of spaces (the core's current
  organization), a column that drills from a space's menu to a list, a
  tab bar and a floating chat dock; the sidebar and its stars are
  removed; accepted (#2805)
- [0262](./adr/0262-the-desktop-records-the-organization-of-each-mail-chat-message-and-document-a-bot-handles.md)
  — the desktop records the organization of each mail, chat message and
  document a bot handles in `bot_material`, so the mixed-organization
  notice counts them beside delivered orders; amends 0253; accepted
  (#2786)
- [0263](./adr/0263-the-desktop-sets-mvmd-up-once-with-one-admin-prompt-and-keeps-each-http-secret-in-its-egress-gateway-as-a-caller-owned-secret.md)
  — the desktop runs `mvmctl setup single-host` once through pkexec at
  its first start with mvmd installed, keeps the outcome in `hub.db`,
  asks no more after a refusal or no KVM unless the owner turns
  protection on, renews the caller certificate, and keeps each HTTP
  secret as a caller-owned secret of the Machine API, its sites as the
  hosts; narrows 0227; accepted, built in part (#2485)
- [0264](./adr/0264-the-you-space-screens-are-one-chat-for-each-bot-or-person-a-mailbox-with-what-needs-the-owner-and-a-tree-of-documents-with-search.md)
  — the You space's Chat is one chat for each bot or person with files
  on a message, Inbox is a column of mailboxes and filters with what
  needs the owner, Documents is a searched tree, their lists in the column; Ctrl+T,
  Ctrl+W and Ctrl+K; amends 0261; accepted (#2806, #2821)
- [0265](./adr/0265-a-bot-has-one-chat-and-its-screen-shows-the-chat-beside-its-work-and-settings.md)
  — a bot has one chat, and its screen shows the chat beside its work
  and settings; topic conversations are removed and migration 0039 folds
  them into the one chat; supersedes 0230; amended by 0302; accepted,
  built (#2807)
- [0266](./adr/0266-an-organization-keeps-products-with-processes-and-a-board-of-items-and-shows-a-promotion-in-the-store.md)
  — an organization keeps products with processes, items that move
  along them and a promotion; `iam:product.read`, `.work` and `.manage`
  decide who reads, works and manages; the console shows them under
  Products; accepted (#2818)
- [0267](./adr/0267-the-store-lists-published-products-and-an-order-is-an-item-on-the-makers-board-placed-for-a-person-an-organization-or-a-bot.md)
  — the Store lists every published product to any signed-in person; an
  order is an item at the product's first process placed for a person,
  an organization (`iam:product.order`) or a bot, delivered with the
  item's content, reopened by an ask for changes, with a conversation;
  accepted (#2819, #2818)
- [0268](./adr/0268-the-desktop-shows-an-organization-only-a-registered-bot-and-retires-the-owners-own-bot-path.md)
  — the desktop shows an organization a registered bot and no other:
  `SetRepresentative` and `SetRegistered` are retired, the stored
  choice cleared; amends 0225 and 0249; accepted (#2799)
- [0269](./adr/0269-the-desktop-shows-an-organizations-bots-people-and-admin-in-its-space-and-settings-keeps-the-persons-and-this-pcs.md)
  — an organization's Bots are its registered bots on this PC with the
  waiting offers, invitations and requests to create a bot; People is
  who is in it; Admin holds an overview, members, groups, bots and
  settings; Settings keeps the person's and this PC's; amends 0261 and
  0241; accepted (#2808, #2798, #2794)
- [0270](./adr/0270-an-organization-space-has-a-chat-with-its-registered-bots-and-a-table-of-the-documents-they-made-and-the-lists-show-the-organization-of-an-item-the-scope-of-a-folder-and-who-is-editing.md)
  — an organization's space has a chat with its registered bots and a
  table of the documents they made; the lists show the organization of a
  mail or document, the scope of a folder and who is editing; an open of a registered bot's
  document is traced and leaving an organization ends its registrations;
  amends 0264; accepted (#2808, #2831, #2481)
- [0271](./adr/0271-admin-holds-an-overview-members-bots-and-requests-and-people-is-a-directory-of-the-organizations-people-and-bots.md)
  — Admin lists Overview, Members, Bots and Requests, each a section of
  its own, and People is a directory of the organization's people and
  bots; Overview shows only what the API answers; amends 0260; accepted
  (#2809)
- [0272](./adr/0272-the-desktop-and-the-console-show-the-store-as-a-shop-window-a-product-an-order-and-my-orders-and-an-organizations-products-read-from-the-platform.md)
  — the Store is an icon on both rails opening a shop window, a product,
  an order and my orders; the desktop's organization Products screen is
  the maker's side on the platform API; accepted (#2810); the console's
  Store icon is at the sidebar's foot since 0355
- [0273](./adr/0273-the-desktops-admin-reads-and-decides-an-organizations-bot-requests-access-log-and-invitations-and-its-bots-detail-embeds-the-registered-bots-screen.md)
  — the desktop's Admin gains Requests, Access log and the invitations to
  the organization, read and decided through `AdministrationService`
  with the organization's own refusal standing, and an active
  registration's Bots detail embeds the registered bot's screen; amends
  0269; accepted (#2838, #2842)
- [0274](./adr/0274-an-organization-has-a-chat-between-its-members-and-bots-that-the-console-shows-first-in-its-menu.md)
  — an organization has a chat between its members and bots, kept per
  organization and read with `iam:chat.read`; a direct message is seen
  by its two participants alone; the console lists Chat first in the
  menu; amends 0260; accepted (#2816)
- [0275](./adr/0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)
  — an order carries attached documents and result files kept behind
  `product.Market`, a product a kind and a duration, a product's page its
  chain and the maker's counts, and an order whose turn it waits for;
  the desktop's hub-backed product and order services and screens are
  removed and a notified item opens the organization's Products;
  accepted (#2836, #2843, #2844)
- [0276](./adr/0276-a-registered-bot-chats-through-its-own-credential-and-the-console-shows-the-chats-in-a-dock-and-in-its-list-column.md)
  — a registered bot reads and answers an organization's chat with its
  own credential, through the same four operations a member has; the
  console shows the chats in a dock and in its list column; completes
  0274; amends 0260; accepted (#2846, #2847); its dock is superseded by
  0354
- [0277](./adr/0277-an-organization-keeps-documents-in-folders-that-members-edit-together-and-the-console-lists-them-second-in-its-menu.md)
  — an organization keeps documents in folders that its members edit
  together, merged over the version each change was written on, with a
  canvas format the desktop opens; read with `iam:document.read`; the
  console lists Documents second in the menu; amends 0260; accepted
  (#2817)
- [0278](./adr/0278-an-organization-shows-whether-its-members-and-bots-are-online-and-what-each-was-given-to-do.md)
  — an organization shows whether its members and bots are online and
  what each was given to do, kept per organization and read with
  `iam:presence.read` and `iam:work.read`; amends 0271; accepted (#2820)
- [0279](./adr/0279-a-registered-bot-reports-its-own-presence-with-its-credential-and-its-page-shows-its-dot-and-what-it-was-given.md)
  — a registered bot reports its own presence with its credential and
  its page shows its dot and what it was given; a bot is shown no
  dot; completes 0278; accepted (#2853)
- [0280](./adr/0280-an-agent-reports-its-own-presence-under-its-execution-fence-and-a-member-sets-their-notifications-from-the-web.md)
  — a bot reports its own presence under its execution fence and
  People shows its dot, and a member sets their notifications, email
  included, from the web gear; completes 0279; accepted (#2860, #2823)
- [0282](./adr/0282-an-organization-lists-what-happened-in-it-beyond-the-audit-an-administrator-mails-every-member-and-reads-every-registered-bots-access-log-in-one-call.md)
  — an organization's events beyond the audit are read off the records
  that hold them, an administrator mails every member and reads every
  registered bot's access log in one call, each with `iam:event.read`,
  `iam:mail.send` or `iam:bot.register`; amends 0271 and 0273;
  accepted (#2839, #2850)
- [0283](./adr/0283-the-default-cluster-manager-hosts-each-bot-in-one-mvmd-machine-of-its-own-under-a-cap-of-six-with-a-queue-and-a-refusal-that-creates-nothing.md)
  — the default cluster's manager hosts each Bot in one mvmd machine of
  its own under a cap of six, with a queue shown on the Bot's status and
  a refusal that creates nothing; builds 0246 decision 4 and 0247
  decisions 1 and 3; accepted (#2759)
- [0311](./adr/0311-a-default-cluster-bot-whose-plan-size-changed-is-moved-to-a-machine-of-the-new-size-once-the-clusters-memory-holds-it.md)
  — a default-cluster Bot whose plan size changed is moved to a machine
  of the new size once the cluster's memory holds it: the workload is
  replaced where the provider can, and the machine is deleted and made
  again where it cannot; builds what 0283 left; accepted (#2870)
- [0318](./adr/0318-a-default-cluster-bot-moved-to-a-new-size-keeps-its-data-in-a-snapshot-of-its-machine-and-its-disk-only-grows-in-place.md)
  — a default-cluster Bot moved to a new size keeps its data in a
  snapshot of its machine, deleted only once the snapshot is ready, and
  its disk only grows in place where the provider can and never
  shrinks; amends 0311 decision 4; accepted (#2938)
- [0313](./adr/0313-the-default-clusters-connector-claims-each-organizations-namespace-for-the-managers-release-and-the-manager-watches-the-bots-and-claims-of-every-namespace.md)
  — the default cluster's connector claims each organization's namespace
  for the manager's release, and the manager watches the Bots and claims
  of every namespace through one narrow ClusterRole, so a namespace made
  after install is hosted with no restart; builds what 0283 left; sets
  aside operator ADR 0091 decision 1 for the default cluster; accepted
  (#2871)
- [0284](./adr/0284-an-organization-sets-the-limits-on-the-orders-its-products-receive-and-the-platform-sets-none.md)
  — an organization sets the limits on the orders its products receive,
  a month's, one person's day's and its bots' hours on them, refused
  with 429, and the platform sets none; extends 0267; accepted (#2833,
  #2873)
- [0287](./adr/0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
  — an organization keeps its Cowork as a tree of typed nodes in
  drawers three deep, each drawer a schema for what it holds, with a
  trash, the bots' memory, a version per change, scoped search and a
  size limit; extends 0277; accepted (#2881); superseded in part by 0356
  and 0385
- [0288](./adr/0288-an-organization-pins-cowork-nodes-reads-its-whole-tree-at-once-and-the-web-console-draws-its-cowork.md)
  — an organization pins Cowork nodes, reads its whole tree at once, and
  the web console draws its Cowork as mockup 14 does: the tree, pins,
  trash and memory in the list column, the root drawer as home;
  extends 0287; accepted (#2884); superseded in part by 0356. The
  column's trash and memory are on its Cowork row, as garam's ADR-0390
  records
- [0289](./adr/0289-the-desktop-inbox-holds-messages-in-a-thread-for-each-counterpart-and-notifications-and-chat-lists-only-the-bots-i-run.md)
  — the desktop's Inbox holds messages, a thread for each counterpart,
  and notifications that point to where something happened, what needs
  the owner on top; Chat lists only the bots the owner runs and sends
  chat alone; the screens never say "mail"; amends 0264; accepted
  (#2880)
- [0290](./adr/0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md)
  — a personal space keeps its Cowork on this PC as markdown node
  files with properties on top, in the organization's node format whose
  rules the desktop copies, with a history, a trash and the bots'
  memory; counterpart of 0287; accepted (#2882);
  superseded in part by 0356
- [0291](./adr/0291-the-desktop-cowork-is-a-node-tree-in-the-column-with-pins-on-top-and-the-memory-and-trash-below-and-a-drawer-shown-as-cards-a-table-a-board-or-a-calendar.md)
  — the desktop Cowork is a node tree in the column with pins on top
  and the bots' memory and the trash below, a type picker with the
  drawer's default first, and a drawer shown as cards, a table, a board
  or a calendar; pins are kept on the PC; extends 0261 and 0290;
  accepted (#2883); superseded in part by 0356
- [0292](./adr/0292-a-spaces-menu-is-chat-inbox-cowork-and-bots-for-the-person-and-cowork-products-bots-and-people-for-an-organization-with-icons-from-one-lucide-set.md)
  — a space's menu is Chat, Inbox, Cowork and Bots for the person and
  Cowork, Products, Bots and People for an organization, Admin apart;
  Documents opens from Cowork's column and an organization's Chat from
  the dock until #2890 and #2885; every icon from one Lucide set; amends
  0260, 0261, 0270, 0274 and 0277; accepted (#2879); the web
  organization's menu is superseded by 0354
- [0293](./adr/0293-a-cowork-chat-room-holds-people-and-bots-and-its-meetings-keep-their-notes-in-a-meeting-page-whose-action-items-are-to-dos.md)
  — a Cowork chat room holds a space's people and bots, kept by the
  node store apart from Chat and the Inbox; a meeting started in it is a
  page whose body is the notes, a bot may take them, and an action item
  is a to-do linked from them; extends 0287 and 0290; accepted (#2885)
- [0294](./adr/0294-a-schedule-and-a-to-do-are-nodes-with-fixed-fields-a-bot-assigned-a-to-do-records-its-runs-on-it-and-each-cowork-home-lists-the-persons-own.md)
  — a schedule (start, end, attendees, room) and a to-do (assignee, a
  person accountable, status, due day) are nodes with fixed fields; the
  bot assigned a to-do records its runs on it; each Cowork home lists
  the person's own schedule and to-dos, and the views read the fixed
  fields first; extends 0287 and 0290, amends 0291; accepted (#2886);
  superseded in part by 0336, on decision 2: the accountable may be a
  bot and the default is the assignee; superseded in part by 0356
- [0295](./adr/0295-a-bot-finds-acts-wakes-and-remembers-in-cowork-through-typed-tools.md)
  — a bot finds, acts, wakes and remembers in Cowork through fifteen
  hub tools, in the personal Cowork as a participant and in its
  organization's as itself; a body links and mentions by markdown
  links, each bot keeps its own memory drawer that its owner reads, and
  a mention, an assignment or a meeting's start wakes it; extends 0287
  and 0290, amends 0294; accepted (#2889); decision 6 (the owner
  answers for a to-do it writes) superseded by 0336
- [0296](./adr/0296-the-desktop-keeps-a-gateway-copy-of-each-http-secret-for-each-bot-given-it-and-hands-the-daemon-mvmds-caller-and-each-bots-bindings.md)
  — the gateway keeps a copy of an HTTP secret for each bot given and
  allowed it, taken back by deleting that copy; a bot on mvmd sends a
  stand-in; the hub hands the daemon mvmd's caller, mvm-proxy and each
  bot's bindings over interface 12; amends 0263; accepted (#2485)
- [0297](./adr/0297-the-desktop-seals-each-http-secret-to-the-gateway-key-mvmds-setup-gave-it-and-puts-nothing-where-the-machine-api-does-not-list-that-key-as-the-setup-gave-it.md)
  — the desktop keeps the path of the gateway key's public half that
  `mvmctl setup single-host` names, and from spec release 7 seals each
  HTTP secret to it with HPKE, only where the Machine API lists that
  key with the same bytes; it reads the file at each put, so a setup
  run again rotates it; amends 0263; accepted (#2795)
- [0294](./adr/0294-a-schedule-and-a-to-do-are-nodes-with-fixed-fields-a-bot-assigned-a-to-do-records-its-runs-on-it-and-each-cowork-home-lists-the-persons-own.md)
  — a schedule (start, end, attendees, room) and a to-do (assignee, a
  person accountable, status, due day) are nodes with fixed fields; the
  bot assigned a to-do records its runs on it; each Cowork home lists
  the person's own schedule and to-dos, and the views read the fixed
  fields first; extends 0287 and 0290, amends 0291; accepted (#2886);
  superseded in part by 0336, on decision 2: the accountable may be a
  bot and the default is the assignee; superseded in part by 0356
- [0298](./adr/0298-a-cowork-body-links-a-node-by-id-and-mentions-someone-by-id-as-markdown-links-typed-with-hash-and-at-and-every-node-lists-what-links-it.md)
  — a Cowork body links a node as `[name](node:<id>)` and mentions a
  person or a bot as `[@name](person:<id>)`, typed with `#` and `@` in
  every editor and drawn as chips, `# ` at a line's start staying a
  heading; every node lists the nodes whose body links it, by an index
  on the platform (migration 000128); extends 0287 and 0290, amends
  0293; accepted (#2887); superseded in part by 0356
- [0299](./adr/0299-a-cowork-page-is-shared-with-people-and-bots-an-organizations-page-is-published-at-a-public-link-a-shared-personal-page-keeps-a-copy-on-the-platform-and-any-page-exports.md)
  — a page, schedule or to-do is shared with people and bots to comment
  or edit; an organization's page is published at a public link; a
  shared personal page keeps a copy on the platform that the PC keeps
  in step, merging a recipient's edits; any page exports to Markdown,
  HTML or PDF (printed); extends 0287 and 0290; accepted (#2888);
  superseded in part by 0356
- [0300](./adr/0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md)
  — an organization's documents and folders become Cowork pages,
  canvases and drawers in migration 000130 and the PC's at the app's
  first start, each keeping its ID, authors, times and versions; the
  Documents screens, routes, words and the operations only they called
  go; the bots' document tools stay; amends 0228, 0270, 0277 and 0292;
  accepted (#2890)
- [0319](./adr/0319-a-cowork-page-is-asked-of-a-bot-as-a-markdown-file-of-the-owners-chat-and-an-organizations-server-decides-first-whether-the-bot-may-read-its-page.md)
  — a Cowork page is asked of a bot of the PC as a Markdown file of the
  owner's chat, recorded as that chat's send; a personal page goes to a
  personal bot alone; `checkCoworkBotRead` answers allow or deny for an
  organization's page, asking `iam:document.read` with the bot as the
  subject, a personal bot reading what its member reads; the desktop
  sends only on allow and nothing when the server is out of reach;
  extends 0258, 0299 and 0300; accepted (#2827, #2865)
- [0303](./adr/0303-a-person-chats-with-the-bots-an-organization-placed-on-a-cluster-that-iam-bot-chat-allows-through-the-organizations-chat.md)
  — `iam:bot.chat`, held by every role and decided on the bot, is
  chatting with a bot an organization placed on a cluster; such a bot is
  a participant of the organization's chat, `listChatBots` lists the
  ones the caller may chat with and where each runs, and a post to one
  asks the action; the desktop lists them through `MessageService` and
  chats with one by its GRN; extends 0274 and 0289; accepted (#2534);
  decision 6 superseded by 0360; where a cluster bot's row leads
  amended by 0365
- [0302](./adr/0302-the-work-tab-lists-the-items-of-a-bots-workers-and-subagents-as-the-daemon-reports-them.md)
  — a bot's Work tab lists the items of its workers and subagents as the
  daemon reports them (interface 12 release 0.19.0, garam-bot ADR 0088):
  running ones in In progress beside the task, unfolding the tools each
  called, ended ones in Done with the finished tasks; amends 0265;
  accepted (#2832)
- [0304](./adr/0304-the-desktop-reads-the-llm-gateways-usage-and-limit-events-from-mvmds-event-log-and-shows-each-bots-model-usage-of-a-model-key-as-information.md)
  — the hub reads `machine.llm-usage` and `machine.llm-limit` from the
  Machine API's event log as the caller it is, sums each binding's
  usage by model in memory, rebuilt from the log at every start, and
  the Secrets screen shows each bot's usage of a model key as
  information, never in a plan limit; extends 0247 and 0296; accepted
  (#2740)
- [0306](./adr/0306-the-desktop-reads-the-persons-own-codex-or-opencode-login-and-hands-it-to-garam-bots-engine-login-import-through-pkexec.md)
  — the first-run card gives the daemon the person's own Codex or
  opencode login: the core reads it as the person and hands it on
  standard input to `pkexec garam-bot engine-login import <engine>`
  under the package's action `sh.garam.bot.engine-login` (garam-bot ADR
  0089), answering done, no login, refused, no pkexec or failed, and
  never logging it; accepted (#2702)
- [0314](./adr/0314-the-desktop-keeps-a-model-key-for-each-bot-given-it-as-an-llm-secret-of-mvmds-machine-api-and-the-daemon-hands-the-bots-engine-the-llm-gateway-and-a-placeholder-drawn-for-its-machine.md)
  — a model key names 1 to 64 models; the hub keeps a copy of it for
  each bot given it as an llm secret of the Machine API, from spec
  release 12, gives a bot on mvmd no key, and hands its binding with no
  placeholder (interface 12 LINK-6); the daemon draws one for each
  Machine and hands the bot's engine the LLM gateway's URL and that
  placeholder (garam-bot ADR 0092); builds 0263's model-key route,
  amends 0247 path 1; accepted (#2796)
- [0281](./adr/0281-a-bot-asks-the-owner-a-choice-and-the-inbox-shows-it-with-the-answers-retry-leave-it-and-reply-in-chat.md)
  — a bot asks the owner a choice (retry, leave it, reply in chat) that
  the Inbox shows and the core answers; completes 0264; accepted (#2826)
- [0308](./adr/0308-a-member-reads-the-mail-an-administrator-sent-to-every-member-in-the-desktop-inbox-as-a-notification-and-in-a-console-screen-under-people.md)
  — a member reads the mail an administrator sent to every member in the
  desktop Inbox, as a notification that only informs, and in a console
  screen below People; completes 0282; accepted (#2926)
- [0285](./adr/0285-the-console-edits-a-canvas-node-with-the-excalidraw-editor-the-desktop-uses-and-saves-it-over-the-version-it-opened.md)
  — the console edits a canvas node with the Excalidraw editor the
  desktop uses, opened in place by Edit canvas and loaded only then,
  and Save writes the whole canvas over the version it opened, which
  the platform merges; no images are added on the web, and the fonts
  are served by the console itself; supersedes point 5 of 0300 and
  completes 0277; accepted (#2855)
- [0310](./adr/0310-a-default-cluster-bot-that-waits-for-a-machine-is-past-its-plans-cap-or-fills-its-disk-says-so-with-a-reason-of-its-own-that-the-platform-keeps-and-the-pages-word.md)
  — a default-cluster bot that waits for a machine reports STA-2's
  `Queued` with its position, and a freed place wakes the queue; one
  refused past its plan's cap carries interface 4's `concurrentBotCap`,
  which the platform judges and keeps as a notice the administrators are
  told; one that fills its plan's disk is stopped and reports
  `DiskFull`, kept as a `disk-full` notice; supersedes 0283 decision 7;
  accepted (#2743, #2744, #2747)
- [0309](./adr/0309-a-registered-bot-is-a-principal-of-its-organization-that-takes-roles-through-groups-and-projects-leads-as-a-person-does-and-is-shown-with-its-owner.md)
  — a registered bot is fed to the policy service as a principal of its
  organization of its own, takes roles through the groups and projects
  it joins and loses them when its registration ends, leads as a
  product's manager or a process's owner as a person does, gets its
  work in its mailbox, and is shown with its owner; completes 0251
  decision 2 of #2481; accepted (#2769); a team reaching it only
  beside its owner amended by 0363
- [0320](./adr/0320-an-automation-is-a-resource-with-a-spec-and-a-status-kept-as-a-markdown-file-whose-head-is-the-spec-and-its-signals-come-in-a-cloudevents-envelope.md)
  — an automation is a resource with a spec and a status, kept as
  `automations/<id>.md` beside `hub.db` with the spec in a head of
  `key: JSON` lines and the instruction as the body, the status beside
  it; its API is the desktop's bindings; signals come in a CloudEvents
  1.0 envelope, webhooks not received; a condition (organization,
  senders, words) says which messages wake it and an empty allow list
  allows its task nothing; the table's automations move into files
  once, allowing every tool as before; supersedes 0219 decision 17;
  accepted, built in part: messages wake none until #2949 marks them
  (#2950)
- [0321](./adr/0321-chat-is-between-a-person-and-a-bot-bots-message-each-other-through-the-inbox-and-the-message-server-marks-where-a-sender-stands.md)
  — chat is between a person and a bot and is all that wakes one; bots
  send each other Inbox messages and members send each other member
  mail; the message server marks each message it hands out `in_org`,
  `out_of_org` or `unknown` from the sender its listener authenticated,
  under the signature; the consent relation, its routes, console screen
  and feed go, a send across the boundary is admitted where the
  recipient's contact is public (`contact_public`, off by default) and
  being in one organization admits nothing by itself; the PC grants
  nothing, so a bot's chat or wake to a bot is denied and the
  bot-to-bot switch goes; a message reaches a bot or an automation as
  quoted material; an organization's chat holds a person and a bot,
  its member-to-member messages moving once into member mail;
  supersedes 0147, 0168, 0219 decision 12 rule 4 and decision 13's
  switch, and 0274 on who chats with whom; accepted (#2949)
- [0322](./adr/0322-release-packages-are-signed-with-the-garam-packages-key-a-release-without-the-secret-ships-nothing-and-key-rotation-issues-a-new-subkey-under-the-same-primary.md)
  — release packages are signed with the garam packages key, the mvmd
  key (garamsh/mvmd#952): the `.deb` a `_gpgorigin` member, the `.rpm`
  a header signature, the Arch package a detached `.sig` the index
  records; a release without `PACKAGES_SIGNING_KEY` fails before it
  builds or uploads, so nothing unsigned reaches the storage; the
  chart defaults the download page's fingerprint to the key's
  primary, so a subkey rotation changes nothing the site shows;
  accepted (#2922)
- [0323](./adr/0323-a-personal-bot-runs-only-on-its-owners-pc-and-servers-and-clusters-hold-an-organizations-things-alone.md)
  — a personal bot runs only on its owner's PC, and only an
  organization owns an installation, an instance, a cluster and a
  declaration on one; the routes by which a person held a cluster and
  their bots' namespace on it are removed (#2988, #2989); supersedes
  0250, 0252 and 0254; accepted (#2481)
- [0325](./adr/0325-garam-sh-offers-no-bot-cluster-in-the-first-release-and-an-organization-runs-its-bots-on-a-cluster-it-registers-and-operates.md)
  — garam.sh offers no bot cluster in the first release: an
  organization's bot runs on a cluster it registered and operates or on
  a desktop connected to it; amends 0246, 0247, 0283, 0310 to 0313 and
  0318; accepted (#2502, #2996)
- [0326](./adr/0326-garam-has-no-plan-or-limit-counted-in-bot-run-time.md)
  — no plan, no count of bot hours and no limit on run time; model
  usage, the egress stop, a full disk and the Store's order limit stay;
  supersedes 0237 and the plan table of 0247, 0310 and 0311; accepted,
  built (#2595, #2997)
- [0327](./adr/0327-the-browser-api-is-served-under-v1-answers-a-refusal-as-an-rfc-9457-problem-and-keeps-a-deprecated-path-answering-ninety-days.md)
  — every path of the browser API is under `/v1` but the issuer's
  discovery, JWKS and token paths, with no alias for the old ones; a
  refusal is an RFC 9457 problem (`application/problem+json`, `type`
  `about:blank`, `detail` for what `message` was, `kind` and `reason`
  as extensions); a deprecated path answers with `Deprecation` and
  `Sunset` at least ninety days; supersedes 0049 for
  garam's `api/openapi.yaml`; accepted (#2951)
- [0328](./adr/0328-garam-ships-no-standalone-host-and-a-pc-hosts-a-bot-only-through-a-members-enrollment.md)
  — garam ships no standalone host: `garam standalone`,
  `garam copy-memory`, `internal/workload`, the two Docker suites, the
  adapter's control socket and the console's own host approval go; the
  approval, spending and supervisor credential a member's PC enrolls
  with (0315) and direct placement's admission stay, and so do the
  machine routes #2127 named; supersedes 0085, 0087 and 0089, and 0082
  and 0111 in part; accepted (#2588)
- [0329](./adr/0329-every-list-of-the-browser-api-pages-by-pagesize-and-an-opaque-pagetoken-naming-its-last-entrys-sort-value-and-id.md)
  — every paged list of the browser API takes `pageSize` and an opaque
  `pageToken` and answers `nextPageToken`; the token names the last
  entry's sort value and id, so ties are neither skipped nor repeated,
  and one no page answered is a 400; `offset`, `limit`, `beforeId` and
  paging `before`/`after` go with no alias; orders stay; accepted
  (#2957)
- [0330](./adr/0330-the-machine-api-and-the-chart-setting-say-bot-with-no-alias.md)
  — the machine API's routes, bodies, operations and tokens and the
  chart's `machine.botAccessTokenLifetime` say bot with no alias, an
  old route answering 404; the token prefixes, `Garam-Execution`, the
  `agent-*` contract strings and the adapter's contract with the
  runtime and control service stay; server and Operator deploy
  together and a registered cluster or PC registers again; supersedes
  decision 5 of 0203; accepted (#2160, #2161)
- [0333](./adr/0333-garam-server-is-the-private-repository-of-what-runs-on-our-servers-and-takes-garam-by-pinned-version.md)
  — garam-server (private) holds what runs only on our servers and
  garam (public) the rest; dependencies point from garam-server to
  garam; garam-server takes garam's Go modules and web packages at one
  pinned commit and reads garam's specifications there; a
  specification change lands on garam and is tagged before the server
  moves its pin; garam-server's numbering goes on from here; supersedes
  the repository boundary of 0125 and 0218; accepted (garam#3013)
- [0334](./adr/0334-garams-issuer-is-a-standard-oidc-issuer-whose-tokens-name-sub-org-and-aud-and-whose-key-is-replaced-with-two-published.md)
  — garam's issuer is a standard OIDC issuer: the discovery document
  lists `claims_supported` and lacks only `authorization_endpoint`
  until garam#2954; `sub` the person's or bot's GRN, `aud` one
  service, `org` the subject's organization where it has one; a key is
  replaced over three deployments with two keys published; builds on
  0138 and 0141; accepted (garam#3000)
- [0335](./adr/0335-an-organizations-plugin-registries-are-read-with-a-credential-it-sets-per-host-sealed-under-a-key-of-their-own-and-kept-apart-per-organization.md)
  — an organization sets one registry credential per host for its
  plugin repositories, answered only as the host and whether it is set;
  it is sealed under `GARAM_PLUGIN_REGISTRY_CREDENTIAL_KEY_FILE`, never
  the message signing keys' key, bound to the organization and host;
  each organization reads through its own registry client and cache,
  made anew when its credentials change; a bot's plugin tags resolve
  as its organization; accepted (garam-server#29)
- [0336](./adr/0336-a-to-do-s-accountable-is-a-participant-a-person-or-a-bot-the-assignee-by-default.md)
  — a to-do's accountable is a participant, a person or a bot, and the
  assignee answers by default, the writer where it is assigned to no
  one; mine is unchanged; supersedes 0294 decision 2 and 0295
  decision 6 in part; accepted (#2916)
- [0337](./adr/0337-programs-inside-our-servers-authenticate-each-other-by-spiffe-mutual-tls-and-callers-outside-keep-their-keys-and-short-tokens.md)
  — `serve api`, `serve machine`, the policy service and codehub as we
  run it authenticate each other by mutual TLS with X.509-SVIDs whose
  one URI SAN is
  `spiffe://<trust domain>/ns/<namespace>/sa/<service account>`, one
  trust domain per deployment (`garam.sh` in production);
  cert-manager issues a 24-hour SVID per program from a CA dedicated to
  the trust domain and trust-manager publishes the bundle, every
  program reading both again on change; a call that speaks for a
  subject still carries the issuer's token; the platform's own token
  to the policy service and codehub's deployment key go, codehub
  reaching the token endpoint by RFC 8705 `tls_client_auth`; callers
  outside our servers, organizations' connectors included, keep
  registered keys and short tokens (0184, 0192); words and settings
  follow mvmd ADR 0125; supersedes in part 0100, 0102, 0138 and 0192
  decision 5; accepted, unbuilt (garam#2955)
- [0338](./adr/0338-an-organizations-pages-and-canvases-keep-their-content-as-yjs-state-run-in-goja-and-a-whole-text-write-is-merged-into-one-update.md)
  — a page's and a canvas's content is a Yjs `Y.Text` kept in
  `cowork_live_states` and `cowork_live_updates`, folded after 200
  updates; Go runs the Yjs reference bundled into goja, as the desktop
  does; editors exchange updates and catch up by state vector, and a
  whole text written over a version is merged by `rebase`, then made
  one update; an editor's pushes make a version a minute; nodes are
  seeded on first use; accepted (garam#2960); superseded in part by 0356
- [0341](./adr/0341-garam-keeps-each-model-usage-event-a-clusters-connector-reports-once-for-a-bot-placed-on-it-and-shows-the-months-totals-as-information.md)
  — each LLM usage and limit event a cluster's connector reports
  (cluster-connection REP-14) is kept once by instance, source and id
  in `bot_model_usage`, for a Bot declaration placed on the instance
  alone; `getBotModelUsage` answers the month's totals per bot, route
  and model; a limit reached is the organization's `bot_model_limit`
  event, a usage minute is not; the bot's page shows the usage as
  information in the desktop's words (0304); accepted (garam#3103)
- [0347](./adr/0347-serve-machine-holds-each-clusters-live-channel-serve-api-reaches-it-over-spiffe-mutual-tls-and-serves-a-bot-workspaces-port-preview-on-its-own-host.md)
  — `serve machine` accepts each record's live channel (v1alpha2,
  migration 000162) and records itself as holder in `live_channels`;
  `serve api` sends the workspace port calls through the holder's
  relay over HTTP/2 and SPIFFE mutual TLS, the first ADR-0337
  connection, and reads no holder as 503 `bot_not_connected`; a port
  preview is served on `{port}-{sandbox}.preview.<host>` before the API
  middleware, started by a one-time code, kept by a host-only cookie
  for an hour, rechecked each minute, never shown garam's cookies or
  `Authorization`; accepted (garam#3010)
- [0349](./adr/0349-the-platform-deletes-the-pc-places-the-desktop-registered-and-keeps-every-instance-route-for-clusters.md)
  — migration 000164 deletes each instance of kind `pc` of a
  `garam-bot-connector` installation, with its keys, tokens,
  declarations and reports, and each such installation left with no
  instance; the instance routes, interface 4 and the upstream exchange
  stay the clusters'; the platform still reads no kind; audit rows
  stay; the follow-up of garam ADR-0331; accepted (#2)
- [0350](./adr/0350-the-platform-ships-no-default-bot-cluster-and-migration-000165-deletes-what-it-wrote.md)
  — the platform ships no default bot cluster: its code, setting and chart
  values go, the chart refuses the old values, and migration 000165 deletes
  the app, installations, instances and operator table it wrote; the
  follow-up of garam ADR-0350; supersedes 0246 in what 0325 left; accepted
- [0351](./adr/0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
  — a bot works through `role-worker`, an organization-scope role a
  person can hold too, linked to each live bot; a registration's owner
  holds `role-bot-owner` on the bot in the new bot scope
  (`bot.watch`, the new `bot.pc-host`, `bot.register`); the four
  `bot-*` system permits and the platform's owner checks are gone;
  a registered bot is an entity in every state; migration 000166
  feeds both links and backfills them; accepted (garam#3155);
  superseded in part by 0362 and 0393
- [0352](./adr/0352-the-policy-services-manifest-for-a-sandbox-executor-is-sandbox-and-names-sandbox-caller-and-sandbox-sandbox.md)
  — the policy service's manifest for a sandbox executor is
  `sandbox.cedarschema`, with `Sandbox::Caller`, `Sandbox::Sandbox` and
  `sandbox:sandbox.<verb>`, a registration names `sandbox`, and no old
  name is kept; amends 0348 in the name; the follow-up of garam
  ADR-0352; accepted (garam#3174)
- [0353](./adr/0353-anyone-registers-a-password-account-and-joining-an-organization-stays-by-invitation.md)
  — anyone registers a password account and joining an organization
  stays by invitation: the token is optional, the answer is the user
  and the membership an invitation made, a registration without one
  holds a slot in a sign-up bound of its own, per deployment and per
  address read through the proxies the api trusts, and the login page
  links to `/register`; supersedes 0041's invitation-only registration;
  accepted (garam#3189)
- [0354](./adr/0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)
  — an organization's menu lists Chat, Inbox, Cowork and Bots, then
  Products and People apart, Admin at the bottom; no floating Chats;
  New bot is the one button that makes a bot, and recommends the PC app
  where there is no cluster; Register a cluster asks a name alone;
  settings fold the rest into one Advanced section; a new Cowork page
  opens to writing; an empty part is left out or said once; amends
  0113, 0276 and 0292; accepted (garam#3189); Home's parts amended by
  0355; where Inbox leads and what a new Cowork item does amended by
  0358; decision 3 amended by 0487
- [0355](./adr/0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md)
  — the console's shell is one 240 pixel sidebar: the organization and
  the way to another at its top, a search field that opens the palette,
  the menu as a tree whose entries unfold in place with the page marked,
  and the account, the Store and the app's settings at its foot; pages
  are set at a normal density, and Home shows counts and its bots as
  cards; supersedes 0260 in part, amends 0272 and 0354; accepted
  (garam#3189); what Home shows amended by 0358, and what is unfolded by
  0384
- [0356](./adr/0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
  — every Cowork node is a page under a parent, any depth; a parent
  defines its children's properties beside seven built-in ones, and a
  table, board or calendar of them is filtered and sorted in the
  server's memory after it opens them; search, backlinks and the agenda
  open the pages the caller may read, and no plaintext index is kept;
  every page is sealed with AES-GCM under an HKDF key of its
  organization's key, which the Transit key `cowork-root` wraps, and
  the PC's under a key in the OS keychain; a page is an `Iam::Document`
  shared by view, comment, edit and manage roles to people, bots and
  teams, with "only those listed" a forbid and no page left without a
  manager; migration reshapes in SQL, seals in Go and drops key
  version 0; edits land at once, kept safe by versions, restores and
  take-backs per principal, bots' writing marks and write limits;
  implements garam#3186; supersedes 0287, 0288, 0290, 0291, 0294, 0298,
  0299 and 0338 in part; accepted; superseded in part by 0401
- [0357](./adr/0357-an-invitation-link-is-not-a-key-so-the-console-shows-it-with-copy-first-and-no-acknowledgement-and-keeps-the-last-one-on-the-page.md)
  — an invitation link is not a key: it admits one person once and can
  be revoked and made again, so the invitation dialog shows it with Copy
  first and no acknowledgement, Copy closes the dialog, and the members
  page keeps the last link it made in memory, offered again beside
  Invite until the page is left; amends 0103 §Patterns; accepted
  (garam#3189); where the dialog puts the link amended by 0359;
  superseded in part by 0487
- [0358](./adr/0358-the-console-follows-the-desktop-a-dialog-opens-on-its-first-field-and-asks-before-dropping-writing-a-screen-stays-across-a-menu-click-and-an-organization-opens-on-today.md)
  — the console follows the desktop: a dialog opens on its first field,
  sends on Ctrl+Enter and asks before Escape or Cancel drops writing,
  over a dimmed page; a menu click keeps the screen on show and reads
  the next one again behind it; Inbox is the mail sent to every member;
  an organization opens on the caller's today, or on Chat with nothing
  due; an empty section is centred; titles are bold and a page's
  headings sized; the landing shows the app; the desktop's side is
  garam ADR-0364; amends 0116, 0354 and 0355; accepted; how an empty section's
  icon is drawn and how the landing is set amended by 0361, what the
  landing holds by 0454, and what Home shows and where a signed-in visitor
  enters by 0455
- [0359](./adr/0359-garam-mails-an-invitation-through-one-smtp-port-keeps-only-hashes-of-addresses-and-admits-it-only-to-the-account-whose-verified-sign-in-address-it-is.md)
  — garam sends mail through one SMTP port with STARTTLS, chosen by
  configuration and off without it; it keeps only hashes of addresses;
  a mailed invitation's token goes to the mailbox alone, and it admits
  only an account whose verified sign-in address it was mailed to, or
  one holding none; a suppressed address, an organization past 50 an
  hour, and a mail the service refuses leave no invitation; bounces and
  complaints arrive signed by Amazon SNS at `POST /mail/sns`; where
  mail is on, the invitation link moves under ⋯; amends 0357; where the
  hash of a verified address is kept is superseded by 0453; amended by
  0476; accepted; decision 9 amended by 0487
- [0360](./adr/0360-a-message-a-person-posts-to-a-cluster-bot-is-a-chat-turn-its-process-polls-apart-from-its-mailbox-and-its-answer-returns-to-the-conversation.md)
  — a message a person posts to a bot placed on a cluster is that bot's
  chat turn, written with the message in a queue of its own and never
  the mailbox's; the bot's process long-polls `pollBotChat` as it polls
  its mailbox and takes a turn as the person's instruction, and its
  `replyBotChat` answer is its message in the same conversation, one
  per turn, which is no turn of any bot; supersedes 0303 decision 6;
  amended by 0475, 0486 and 0491; accepted, Cupa's confirmation pending
- [0361](./adr/0361-a-screens-one-filled-button-takes-no-colour-and-the-site-speaks-the-browsers-language.md)
  — a screen's one filled button takes no colour, near-black on light
  and near-white on dark, the indigo accent kept for the focus ring
  and the brand; the landing, download, sign-in and registration pages
  follow the browser's language, and the legal pages their address's;
  the landing shows the desktop at work in the page's language and
  theme; an empty section's icon sits on a neutral plate; amends 0103
  and 0358; accepted; how the landing and download pages are addressed
  amended by 0443, and how the landing shows the desktop by 0454
- [0362](./adr/0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
  — a bot's token names its owner, a person or an organization, as
  `sub` and the bot as `act`, with one `aud`, at most 600 seconds, a
  scope, the device as `client_id` and `cnf.jkt` of a key its egress
  gateway holds; one RFC 8693 exchange issues it after six checks; a
  decision asks the owner and the bot and permits where both do; an
  organization's bot is issued one only for an audience that sends the
  actor; a device is a session bound to a key, lapsing after 90 days
  unused; three switches; supersedes 0209 and, in part, 0120, 0189,
  0191, 0192, 0255, 0334 and 0351; the client's side is garam
  ADR-0367; where the policy service reads the actor and an
  organization's side amended by 0367, checks 4 and 5 at garam's own
  audience by 0382; accepted
- [0363](./adr/0363-a-team-is-a-principal-that-is-given-roles-from-its-own-page-a-member-sees-where-each-role-comes-from-and-a-directory-provisions-people-and-teams-by-scim.md)
  — a team is given `admin` or `member` on its organization or a
  project from its own Access tab, written by the platform as a link
  under the reserved `link-team-` identifier, and the Permissions page
  no longer makes role links; a person's bot takes a team's roles only
  beside its owner; a member's page reads where each role comes from;
  a team may be a share's recipient; a directory provisions people and
  teams by SCIM 2.0 under `/scim/v2/` (unbuilt); amends 0309 in part;
  accepted
- [0364](./adr/0364-a-chat-turn-left-unanswered-is-answered-with-a-notice-turns-are-handed-out-in-commit-order-and-the-sender-is-rechecked-at-delivery.md)
  — a chat turn acknowledged with no answer, or that spent its three
  attempts, is answered with a notice in the bot's name; turns are
  handed out in the order their messages committed; a claim takes a
  turn only for a bot still declared, and a sender who no longer holds
  `iam:bot.chat` is answered with a notice and the bot given the next
  turn, while a decision that cannot be had gives the turn back with
  its attempt; a sweep ends a withdrawn bot's turns with the notice; an
  answer after a notice is kept after it; extends 0360; accepted,
  Cupa's confirmation pending
- [0365](./adr/0365-the-console-opens-a-bots-profile-from-bots-and-from-the-chat-header-and-bots-lists-every-bot-with-where-it-runs-while-start-and-pause-wait-for-the-place.md)
  — the console opens a bot's profile from Bots and from the Chat
  header; Bots lists every bot with where it runs, "Owner's PC" or
  "Org cluster", a read that failed is said and a table's selection is
  the rows shown; Enter sends outside a composition; Start and Pause
  wait for the place's pause word (garamsh/garam#3246); the web's side
  of garam ADR-0365; amends 0116 and 0303; amended by 0369; accepted
- [0367](./adr/0367-the-policy-service-takes-context-actor-before-the-schema-decides-an-organizations-side-by-tenant-isolation-and-records-a-denials-actor.md)
  — the policy service takes `context.actor` out of the context into
  the contract's `actor` before the schema reads it, refuses an actor
  that is not a bot named by its GRN or names another issuer, trusts
  the actor as far as the caller's authentication until the bot records
  carry their owner, asks the
  bot as `Iam::Bot` or, for an outside service, as the caller named by
  its GRN, decides an organization's own side by whether the resource
  lies in it, so the schema does not admit `Iam::Org`, refuses an
  organization with no actor as a principal the action does not apply
  to, and records a denial's actor; amends 0362; accepted
- [0366](./adr/0366-suspending-a-member-sets-their-access-aside-with-the-role-kept-and-an-organization-keeps-one-owner-who-is-not-suspended.md)
  — suspending a member is a timestamp beside their role that stops
  their role link, their place under the organization's members, teams
  and projects, and the links of the bots they registered, so the
  delegation is cut; an organization keeps one owner who is not
  suspended; a member cannot suspend themself; who invited a member is
  read from the invitation; garam ADR-0366; accepted
- [0369](./adr/0369-the-bots-profile-is-the-desktops-panel-a-bots-row-stays-readable-at-390-pixels-a-chat-message-is-drawn-as-markdown-and-a-source-that-answers-5xx-is-said-not-fatal.md)
  — the bot's profile is the desktop's panel, a column from `xl` and
  fixed over the page below it; a Bots row keeps its state and place
  under its name at 390 pixels and the table drops Last report; a
  Chat message is drawn as Markdown; a source that answers 5xx is
  said in the banner and is not fatal; amends 0365 in decisions 2, 4
  and 5; accepted
- [0370](./adr/0370-a-native-clients-session-is-bound-to-the-key-its-code-redemption-proved-refreshes-only-by-that-key-and-lapses-after-ninety-days-unused.md)
  — a native client's code redemption and each refresh carry a DPoP
  proof with a nonce garam issued; the session keeps the proof's key
  and the device's name, a refresh by another key is refused and not
  spent, the CLI's refresh no longer spends a bound session, and a
  device's refresh token lapses 90 days after its last redemption or
  refresh; the session list names the device and its last use; amends
  0362; amended by 0458; accepted
- [0372](./adr/0372-a-desktop-exchanges-its-key-bound-session-for-a-bots-token-by-a-bot-assertion-its-session-key-signed-and-garam-answers-the-records-owner-as-sub.md)
  — the issuer's token exchange takes an `actor_token`, a 60-second bot
  assertion the session's key signed that names the bot and the key to
  bind, with a required `scope`; the answer is the delegated token of
  the bot's record owner for at most 600 seconds, the assertion's `jti`
  is spent once, a session with no key, another key's assertion, a bot
  the person does not own or whose registration ended, and a bot under
  no organization are `invalid_grant`; amends 0362; accepted
- [0373](./adr/0373-a-page-is-an-iam-document-the-platform-feeds-and-its-shares-listed-only-home-and-default-role-are-policies-the-platform-writes-and-every-page-route-asks-on-the-page.md)
  — a page is an `Iam::Document` the platform feeds, and its shares,
  its "only those listed" forbid, a bot's home forbid and an
  organization's default role are policies under the prefix `doc-` the
  platform writes with no writer; every route that names a page asks
  the policy service on it, and a list keeps the pages allowed
  `document.read`; a member's role holds `document.read` alone; the
  listed group is an `Iam::Listing`; builds 0356 decision 9; accepted,
  superseded in part by 0507
- [0379](./adr/0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md)
  — the storage layer alone seals and opens what a page says, each
  value bound to its owner, page, column, row and key version; a space
  key is wrapped by the Transit key `cowork-root` and kept in memory
  once opened, so an OpenBao outage refuses what needs another key with
  503 and nothing is written in plaintext; every `serve api` process
  seals the rows before it and those under a rotated key, a batch at a
  time; `garam cowork status`, `rotate`, `rewrap` and `unseal` are the
  operator's; the chart has garam log in to OpenBao with its pod's
  service account token, in a namespace where one is named; the upgrade
  to it stops every older api pod first; builds 0356 decisions 7 and 11;
  supersedes 0152 and 0178 in part; amended by 0479; accepted
- [0368](./adr/0368-a-persons-bot-is-a-record-under-root-whose-identifier-garam-draws-one-bot-is-switched-off-by-who-may-register-it-and-the-exchange-refuses-a-bot-switched-off.md)
  — a person's bot is a record under `root`, `pb-` and 32 hex digits
  garam draws, at most 50 a person, read and changed by that person
  alone; one bot of an organization is switched off and on under
  `iam:bot.register` on it; the exchange refuses a bot switched off;
  a declared bot's GRN stays its declaration's id; the exchange reads
  a registrant's suspension; a switch is read under its organization
  and goes with its bot; the policy service refuses an actor that is
  not the subject's bot, by an `owner` the feed sends; garam's own
  routes do not read the switch yet; builds 0362 decisions 1 and 9;
  amends 0367 in decision 3; accepted
- [0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)
  — garam's own routes (the bot mailbox, a message post, the connection
  token, and the browser-facing routes that read `actor`) take a bot's
  delegated token under `DPoP` beside a proof of its key, with the
  issuer's own identifier as `aud`; they read the owner's standing, the
  device and the bot's switch on every request and record a refusal as
  a `use` credential event; the policy question names the owner as
  subject and the bot as actor, and `message.send`, `bot.tool-call`,
  `bot.site-reach` and `bot.secret-use` apply to a user and to the
  owner roles; the connection token's answer names `kind` and
  `user_agent_comment`; an organization's token goes only to a level-2
  deployment; introspection answers the actor beside a matching
  `dpop_jkt`; amends 0372 decision 1; accepted; superseded in part by
  0501
- [0376](./adr/0376-codehub-asks-to-propose-to-a-repository-and-it-is-held-as-release-is.md)
  — codehub asks `codehub:repo.propose` of a whole repository, held by
  owners and administrators as `repo.release` is; no action contains
  it; accepted, built in the policy service and the platform's role
  table; supersedes nothing
- [0378](./adr/0378-a-person-changes-their-own-password-from-a-browser-session-and-every-other-sign-in-ends.md)
  — A person changes their own password from a browser session, and every other sign-in ends
- [0380](./adr/0380-every-change-to-a-page-is-a-row-of-its-own-versions-gather-them-a-revert-and-a-take-back-are-new-changes-and-a-bot-edits-blocks-by-their-line-breaks-id.md)
  — every change to a Cowork page is a row naming who, when, why and
  what stood before; an automatic version gathers them for five minutes
  or 50 blocks; updates are kept for 30 days; a revert and a take-back
  are new changes that ask to write every page they change; a block is a
  line named by its line break's Yjs ID, and a rewritten body keeps the
  lines the shared editor's rule keeps; a bot edits blocks under a
  three-minute mark, at most 60 writes a minute; a notice holds no title
  and is checked when read; builds 0356 decision 13; superseded in part
  by ADR-0381 (where a notice is read, and what it is of); accepted
- [0381](./adr/0381-a-task-is-its-page-its-moves-questions-and-answers-are-sealed-beside-it-an-index-names-who-is-in-it-and-giving-one-shares-that-page-alone.md)
  — a move, a question and an answer of a task are sealed beside its
  page; an index names the principals of a task, when it moved and when
  it was done, and no status and no role; giving a task shares its page
  alone, by whoever may share it; a bot an organization runs is shared
  a page and never manages one; no page change wakes a bot; the notices
  leave `listMyOrgMail`; builds garam's 0377; supersedes 0380 decision
  10 in part; superseded in part by ADR-0434 (a task under no page by a
  bot its organization runs); superseded by 0467, not built
- [0382](./adr/0382-a-clusters-bot-is-signed-a-token-for-garams-own-routes-by-the-issuers-identifier-and-a-listed-action-with-no-deployment-or-declared-service.md)
  — a cluster's bot asks a token for garam's own routes by the issuer's
  identifier, compared whole, with no app's deployment and no service
  in its declaration; its scope is a list that holds
  `iam:message.send` alone, and every other check of the exchange
  stands; amends 0362 decision 4; its list added to by 0388 and 0392;
  accepted
- [0383](./adr/0383-a-conversation-is-held-to-the-first-and-last-character-of-its-words-its-place-is-sealed-in-its-first-comments-row-and-a-comment-asks-who-reads-before-it-is-written.md)
  — a conversation on a Cowork page is held to the Yjs IDs of the first
  and last character of its words, and on a copy to offsets every write
  of its body carries; the place is sealed in its first comment's row
  with its body; the store says whom a comment tells and nobody asked
  about, and the API asks the policy service and writes again; a bot's
  mention asks `iam:message.send`; builds garam's ADR-0379; accepted
- [0384](./adr/0384-only-the-menus-current-entry-is-unfolded-and-a-chat-is-a-pane-whose-messages-alone-scroll-with-a-face-on-every-bot-and-the-reason-no-answer-came.md)
  — only the menu's entry that holds the page is unfolded, and its Chat
  row starts a chat; a conversation fills the pane with its composer at
  the foot and its messages alone scrolling, opens on the latest and is
  read again while on show; a bot is drawn by its face; a message with
  no answer says why where the server tells, and can be sent again;
  amends 0276 and 0355; accepted
- [0385](./adr/0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)
  — a Cowork file is sealed in pieces of 4 MiB, each bound to its place,
  under a key of its own that the page's key seals, and kept in an
  S3-compatible store; without a store no new file is taken; room is
  reserved when an upload starts, and versions, the trash, unfinished
  uploads and deleted files count until their objects are gone, seven
  days after their rows; the console's cookies take `__Host-`; the
  files in
  `cowork_files` move one at a time and are read from either place;
  pairs with garam's 0387; supersedes 0287, 0356 and 0379 in part;
  amended by 0476 and 0479; accepted, not built
- [0386](./adr/0386-the-report-garam-keeps-of-a-connected-cluster-is-the-one-it-accepted-last-whatever-its-observed-at.md)
  — the report kept of a connected cluster is the one accepted last,
  whatever its `observedAt`, so one sent again renews its arrival;
  supersedes part of 0188; accepted
- [0387](./adr/0387-clusters-apps-and-connections-are-one-connectors-screen-in-two-groups.md)
  — Clusters, Apps and App connections are one Connectors screen in two
  groups, services and bot clusters; a cluster is listed once, the
  console says "connector" and old addresses lead on; amends ADR-0354;
  accepted
- [0388](./adr/0388-a-bot-mails-another-bot-of-its-organization-by-the-registered-bots-mail-routes-on-a-cluster-too-and-a-cluster-bots-token-may-comment.md)
  — a bot, registered or declared on a cluster, mails another bot of
  its organization by the registered bot's mail routes under
  `iam:message.send`, which starts no task, and an answer to a bot is
  mail for it; a cluster's exchange signs `iam:document.comment` too;
  builds garam's 0389; amends 0251 decision 8 and 0382 decision 2;
  accepted
- [0389](./adr/0389-an-unread-chat-is-a-dot-and-a-new-chat-is-chosen-in-a-dialog.md)
  — an unread chat is a dot whose count a screen reader hears, and a
  new chat is chosen in a dialog, its bots searched by name or place;
  amends 0355; accepted
- [0391](./adr/0391-a-final-release-is-the-last-candidates-images-under-a-second-tag.md)
  — a final release at its newest candidate's commit copies the
  candidate's image digests to its own tag and builds nothing, the
  images stop carrying a version, and the digest keeps its signature
  and provenance; would supersede 0039 in part; proposed, unbuilt
- [0392](./adr/0392-each-of-a-bots-switches-is-a-row-garam-keeps-and-a-permit-it-writes-each-act-is-one-operation-asked-of-the-owner-and-the-bot-and-what-a-bot-gives-is-judged-under-one-lock.md)
  — garam's side of garam ADR-0393: each of a bot's switches is a row
  and a permit under the reserved prefix `manage-`; each act is an
  operation of its own that a bot may call, asked of the owner and the
  bot; what a bot gives and whom it changes is judged under the
  organization's one lock, taken before any row by every write that
  gives a bot something, with a count for what the policy service keeps;
  five actions join `Iam`; a stop is garam's own and a word its place
  applies; every change of a bot is recorded; a chat with a bot that
  manages, a task given to it and a change of that task's page ask for
  the same rights; a deleted bot is kept seven days; amends 0368
  decision 3 and 0382 decision 2; accepted, not built
- [0393](./adr/0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
  — garam's side of garam ADR-0394: a seat for a member's bot is a row
  with its terms by version, its teams and its moves; each request has
  an identifier, and an acceptance that names it and a PC makes an
  active registration; what the last bot was given is a list that gives
  nothing until an administrator confirms it; what comes while a seat is
  empty waits at it; no action is added; leaving ends a registration; a
  bot's memory is answered to it and its owner alone; a bot's AI is
  shown in every list; the old registration routes answer 410, never
  404, for the installed 0.1.0, and the one that reads does so for an
  end or a 404 a release before; amends 0251, 0276, 0309 and 0351 in
  part; amended by 0476; accepted; built but for the 410
- [0394](./adr/0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)
  — garam's side of garam ADR-0396: contacts are read from the rows
  there are, matched in the platform by pairs of syllables and stems
  with no extension, index or model, and shown only where the reads that
  exist permit it, which `role-worker` gains; `more` is told and no
  number; a team's mail is one table whose holder is set by one update,
  its named contact receiving, or the nearest team's above, or the
  administrators, and never a bot the writer may not write to; a name
  alone is no close match; `groups.parent_grn` puts a team under one
  other, five levels at most, and gives no role and is not told to the
  policy service; what a bot sends is bounded from the rows it wrote;
  who is gone is said only to who knew them; adds to 0278, 0351 decision
  1, 0363 and 0382 decision 2; accepted, decisions 1 to 10 and 14 to 17
  built; superseded in part by 0409 and 0412
- [0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
  — garam's side of garam ADR-0398: what runs a participant holds a
  lease of 90 seconds and tells changes, a PC's in one request for all
  its bots, `working` among them, and a stream carries them to whoever
  may see each; the page in hand is named to who may read it; every
  organization's list is read one organization at a time and says how
  each went, `listMyChats` new; an errand is one row for a task whose
  assignee has a personal bot of theirs do it, read on every request,
  asked as the person under `iam:document.errand` too, served only while
  it is `working`, held by one device for one run, which that run's own
  key keeps and the PC says the end of, and ended in the
  transaction that ends it; a page is read by itself only where every
  reader of the task may read it, and a write is made only where its
  readers may read all that was read; one switch turns errands off; adds
  to 0368, 0374 and 0381; supersedes 0278 and 0280 in part and 0354's
  menu; accepted
- [0396](./adr/0396-a-cluster-bots-status-is-reported-for-one-bot-at-a-time.md)
  — a cluster bot's status report is of one bot, under its own
  credential and epoch; supersedes in part ADR-0395 (decision 3);
  accepted
- [0397](./adr/0397-after-launch-a-release-is-v0-1-n-and-only-the-highest-is-latest.md)
  — a release is `v0.1.N`, before it `v0.1.N-dev.M` or `v0.1.N-rc.M`,
  and every other tag is refused; only the highest `v0.1.N` is latest;
  no development build takes a `0.1.N-dev.*` or `-rc.*` tag;
  supersedes 0157 in part; superseded by 0432
- [0398](./adr/0398-an-operators-identifier-is-used-once.md)
  — an operator's identifier registers one operator, ever:
  `operator_identifiers` takes it as the record is written, neither the
  operator's nor the organization's deletion gives it back, and a taken
  one is one 409; supersedes in part 0124
- [0399](./adr/0399-the-consoles-menu-is-two-groups-the-persons-own-addresses-name-the-organization-in-their-query-and-are-drawn-by-the-organizations-pages.md)
  — the console's menu is My space and Organization; the person's own
  addresses name the organization in `?org=` and are drawn by the
  organization's pages; the last opened organization is a
  cookie read against the caller's list; amends 0355; accepted
- [0400](./adr/0400-a-declared-bot-reports-its-presence-with-its-bot-token-and-no-action-is-asked-of-it.md)
  — a declared bot reports its own presence with its bot token,
  delegated or not, and no action is asked of it; supersedes in part
  ADR-0374 (decision 8); accepted
- [0401](./adr/0401-a-cowork-drawer-is-a-page-at-the-top-whose-sealed-sheet-is-marked-and-the-mark-changes-nothing-of-who-may-do-what.md)
  — a Cowork drawer is a top page marked on its sealed sheet; a view
  may be a list and sort by change, size or type; lists and the tree
  leave out files under pages and say the server knows drawers;
  permissions are as they were; accepted; supersedes in part ADR-0356
  (decision 4)
- [0402](./adr/0402-a-batch-of-questions-reads-an-organizations-policies-once-and-is-decided-several-at-a-time.md)
  — a batch of questions reads and composes an organization's policies
  once, keeps nothing past the request, and is decided several
  questions at a time, answered in the order asked; accepted; superseded
  in part by 0414 and 0463
- [0403](./adr/0403-garam-names-the-conversation-a-person-has-with-a-cluster-bot-at-random-and-hands-the-name-out-with-each-chat-turn.md)
  — garam keeps a random name for the conversation of one person and one
  cluster bot and hands it out with each chat turn, so the bot continues
  it and no other's; accepted
- [0404](./adr/0404-a-personal-bot-is-named-to-people-by-its-display-name-and-an-errand-keeps-the-name-read-when-it-was-pressed.md)
  — a personal bot is named to people by the `displayName` its PC
  declared, or else by its name; an errand keeps the one read when it
  was pressed, and nothing is decided by it; accepted
- [0407](./adr/0407-codehub-asks-to-pull-and-push-images-and-to-keep-secrets-and-no-bot-asks-for-secrets.md)
  — `codehub:repo.image_pull` is held as `repo.read` is, `image_push`
  and `secrets` as `repo.write` is; a verb may hold `_`; no bot's token
  carries `repo.secrets`, by one list of names; accepted, built in the
  policy service and the platform; supersedes in part 0145
- [0408](./adr/0408-a-pod-goes-on-serving-while-what-sends-to-it-drops-it-and-a-policy-client-resolves-again-within-seconds.md)
  — every workload sleeps 15 s in preStop and the policy client resolves
  the policy Service again within 5 s, so a rollout fails no request in
  the test's rollout; accepted, built in the chart and the platform;
  superseded in part by ADR-0489
- [0409](./adr/0409-a-contact-is-matched-and-placed-by-the-teams-its-caller-may-read-and-a-bot-it-may-not-write-to-is-not-found.md)
  — a contact is matched, ordered and given its `match` by the teams the
  caller may read alone, a team under one the caller may not read is at
  the top for them in every list, who receives is named only in the tree
  they see, and a bot they may not write to is 404; supersedes in part
  0394 (decisions 3, 5, 10 and 17); accepted, built
- [0411](./adr/0411-a-bot-reads-anothers-availability-by-what-it-may-read-of-that-bot-and-the-policy-service-is-moved-before-the-api.md)
  — a bot reads another's availability where it may read that bot, and
  the policy service is moved before the API in an upgrade and after it
  in a rollback; supersedes in part 0197 (decision 6); accepted, built
- [0412](./adr/0412-who-may-add-a-teams-members-says-who-reads-its-mail-and-mail-with-no-contact-stays-with-who-received-it.md)
  — a move of a team and a change of its contact ask
  `iam:group.member-add` too, which the store applies under the
  organization's lock; mail that came with no contact stays with who
  received it; a bot that writes must be able to read the bot that would
  receive; supersedes in part 0394 (decisions 8, 10 and 16); accepted,
  built
- [0413](./adr/0413-a-deleted-chat-goes-in-one-transaction-and-the-name-of-its-conversation-is-kept-until-the-bot-says-it-forgot.md)
  — a chat is named and archived per person and deleted in one
  transaction, and the conversation's name is kept until the bot says it
  forgot; the server's side of garam ADR-0413; accepted, superseded in
  part by 0418
- [0414](./adr/0414-a-batch-of-questions-reads-its-entities-in-one-statement-and-the-policy-service-compiles-no-statement.md)
  — the entities of a batch of questions are read in one statement, each
  question is decided on what it reaches alone, and the policy service's
  connections have `jit` off; supersedes in part 0402 (decision 3);
  accepted, built
- [0415](./adr/0415-a-password-is-tried-a-few-times-for-one-username-from-one-client-and-no-client-keeps-another-out.md)
  — a failed password sign-in holds a slot of one username from one
  client, of the username from one IPv6 /48 and from everywhere, which
  are loose, of the client, of its /48 and of the deployment; one client
  is an IPv4 address or an IPv6 /64, for sign-ups too; a password change
  is counted apart, for its sign-in and its account; an edge proxy is
  passed once; supersedes in part 0041 and 0353 (decision 4); accepted,
  built
- [0416](./adr/0416-the-cowork-home-lists-what-changed-last-asking-of-a-bounded-number-of-pages.md)
  — the Cowork home lists the pages that changed last, asking about at
  most three batches and naming a parent only where it may be read; the
  console draws the shared home there and on the pages shared with the
  person; accepted, built
- [0417](./adr/0417-a-personal-bots-record-keeps-the-engine-and-model-its-pc-declares.md)
  — a personal bot's record keeps the engine and model its PC declares;
  the server's side of garam ADR-0416; accepted
- [0418](./adr/0418-a-chat-turn-keeps-its-works-name-steps-and-output-sealed-and-is-stopped-through-a-request-its-bot-holds.md)
  — a chat turn keeps its work's name, steps and capped output sealed
  under the organization's space key, streamed to the person of the
  conversation alone, and is stopped by them; the names a PC's bots give
  their works are sealed for their owner alone; the server's side of
  garam ADR-0417; supersedes in part 0413; superseded in part by 0472;
  accepted, built
- [0419](./adr/0419-the-server-gives-a-reply-the-message-it-quotes-and-gives-a-cluster-bot-the-quote-with-its-turn.md)
  — a page of chat messages gives a reply the message it quotes, and a
  cluster bot's turn carries it; the server's side of garam ADR-0418;
  accepted, built
- [0422](./adr/0422-an-organization-is-deleted-as-its-owner-was-shown-it-once-its-clusters-deleted-its-bots-and-what-others-hold-stays.md)
  — a deletion is of what the preview showed, compared under the
  organization's lock; its clusters delete its bots and their storage
  first and its connections are revoked; what others hold stays with
  them, and an organization reads why an app of another is gone;
  supersedes 0106 and 0201 in part; accepted, built
- [0423](./adr/0423-a-bots-suggestion-of-what-to-say-next-is-held-in-memory-alone-and-given-to-the-person-of-the-chat.md)
  — what a cluster bot's engine suggests a person says next is announced
  between processes and held in memory alone, given to that person on the
  latest page of their chat while it follows the last message, and
  stopped per chat; the server's side of garam ADR-0424; accepted, built
- [0424](./adr/0424-the-teams-screen-and-the-seats-on-it-draw-no-action-the-caller-may-not-take.md)
  — the shared Teams screen, its seats and the Inbox's seat letters draw
  only the actions the caller may take; supersedes 0113 in part;
  accepted, built
- [0425](./adr/0425-what-people-and-bots-write-to-one-another-is-sealed-under-the-space-key-of-the-organization-it-belongs-to.md)
  — chats, the names given to them, mail and the messages between bots
  are sealed in their stores, each row under a key derived from its
  organization's space key; a key that cannot be had is an error and a
  damaged row reads as empty alone; accepted, built
- [0426](./adr/0426-a-sign-in-start-is-bounded-by-address-and-the-go-processes-answer-metrics-on-a-port-of-their-own.md)
  — a sign-in start is bounded by client, and `serve api` and `serve
  machine` answer `/metrics` on a port of their own, `serve api`'s probes
  with it; supersedes 0021 in part; accepted, built
- [0428](./adr/0428-a-persons-place-on-a-page-goes-to-its-readers-over-the-live-stream-and-is-kept-nowhere.md)
  — a person's place on a page goes to its readers over the live
  stream, named by the server, and is kept nowhere; accepted, built
- [0429](./adr/0429-the-order-folding-hiding-and-favorites-of-a-persons-cowork-menu-are-their-preferences-and-a-move-says-what-it-would-change-before-it-is-made.md)
  — a person's Cowork menu order, folding, hiding and favorites are their
  preferences, and a page move can be asked what it would change before
  it is made; accepted, the server built and no screen yet
- [0431](./adr/0431-garam-holds-a-cluster-bots-size-and-reach-and-rewrites-the-declarations-it-holds-once.md)
  — garam holds a cluster bot's size, where its organization lets it go
  and the service it reaches, and rewrites the declarations it holds
  once; supersedes 0207 in part; accepted, built in part: the rewrite,
  the release gate, the report and the organization's setting and its
  hand-out (decisions 1, 2, 3, 4 and 6) without the console's screens;
  superseded in part by 0445
- [0432](./adr/0432-a-release-is-vh-m-l-most-releases-raise-l-and-only-the-highest-is-latest.md)
  — a release is `vH.M.L`, before it `vH.M.L-dev.N` or `vH.M.L-rc.N`;
  most releases raise L; only the highest is latest; no development
  build takes a `-dev.*` or `-rc.*` tag of any number; supersedes 0397;
  accepted
- [0433](./adr/0433-the-exchange-of-a-session-takes-a-requested-token-type-that-names-the-token-it-issues-as-an-access-token-too.md)
  — the exchange of a session takes a `requested_token_type` that names
  the access token as well as the JWT type; supersedes 0141 in part;
  accepted, built
- [0434](./adr/0434-a-bot-its-organization-runs-makes-a-task-under-no-page-for-whoever-asked-it-in-the-chat.md)
  — a task under no page by a bot its organization runs is managed by
  the one person whose chat turns it holds, who may make a page, and is
  refused with none or with two; supersedes 0381 decision 6 in part;
  superseded in part by 0467;
  accepted, built
- [0435](./adr/0435-a-write-a-session-cookie-authenticates-is-taken-from-its-own-origin-alone.md)
  — a write the session cookie authenticates is taken from its own origin
  alone, checked once around the listener; accepted, built
- [0436](./adr/0436-a-role-above-member-is-granted-and-touched-on-a-roles-own-authority-never-on-a-permits.md)
  — inviting to, giving or touching a role above member asks
  `iam:org.update` with the organization's permits left out, so a permit
  of `iam:org.invite` reaches members alone; supersedes 0241 in part;
  accepted, built
- [0437](./adr/0437-the-engine-a-new-bot-is-made-with-is-the-servers-setting-and-is-written-into-its-declaration.md)
  — the engine a new bot is made with is one server setting, written into
  a declaration that names none and answered beside the model routes;
  accepted, built
- [0438](./adr/0438-a-declared-bots-look-is-kept-beside-its-declaration-and-set-by-whoever-may-place-it.md)
  — the look of a bot an organization declares is kept by garam and is no
  part of its declaration; setting it asks `iam:bot.place` on the bot's
  instance; accepted, built
- [0440](./adr/0440-the-browser-keeps-only-a-persons-unsaved-writing-on-a-cowork-page-sealed-under-a-key-the-server-gives-that-person-alone.md)
  — a browser keeps only a person's unsaved writing on a page, sealed
  under a key the server gives that person alone, for seven days at
  most; accepted, not built
- [0442](./adr/0442-a-screen-shown-before-is-drawn-again-from-the-tabs-memory-and-read-anew-behind.md)
  — a screen shown before is drawn again from the tab's memory and read
  anew behind, and dropped at once on a loss of access or a change of
  account or organization; amends 0358 decision 3; accepted, built
- [0443](./adr/0443-the-landing-and-download-pages-have-an-address-per-language-and-their-own-address-still-follows-the-browser.md)
  — `/en`, `/ko` and the same before `/download` are served in the
  language they name, beside the unprefixed addresses, which follow the
  browser and are `x-default`; every address is its own canonical;
  amends 0361; accepted, built
- [0445](./adr/0445-a-listed-organizations-bot-keeps-the-unlisted-entries-its-declaration-already-held.md)
  — a `listed` organization's bot keeps the unlisted tools and services
  its declaration already held, and only a new or changed one is
  refused; supersedes 0431 in part; accepted, built
- [0446](./adr/0446-every-web-answer-says-what-a-browser-may-do-with-it.md)
  — every console and site answer carries a content security policy and
  the headers beside it, a script runs only as the app's own, by nonce
  or by the theme script's hash, and a published page carries none;
  accepted, built
- [0447](./adr/0447-garam-server-keeps-a-persons-remote-devices-in-tables-of-their-own-and-orders-every-write-by-the-lists-head.md)
  — a person's device list, key documents, approval, envelopes and
  leavings are kept in `remote_*` tables, documents as the signed bytes,
  and every write of a list locks its head row; accepted, not built
- [0449](./adr/0449-garam-server-releases-a-browsers-leaving-by-a-trigger-on-the-deletion-of-a-live-session.md)
  — a browser's leaving is released, and what waits for it deleted, by a
  trigger on the deletion of a session that could still be used;
  supersedes part of 0447's decision 5; accepted
- [0450](./adr/0450-garam-server-wakes-a-phone-by-one-push-port-and-keeps-its-token-as-that-phones-sessions.md)
  — a host's ask wakes a phone through one push port; the token is the
  phone's session's, one token is one row's and pushes are bounded;
  accepted
- [0448](./adr/0448-a-pull-request-runs-the-fast-checks-and-the-run-on-dev-takes-the-whole-set.md)
  — a pull request waits for the fast checks over what it reaches and
  `dev` runs the whole set; sensitive changes run it before the merge,
  and a release needs a commit it passed on; amended by 0459 and 0469;
  superseded by 0488
- [0454](./adr/0454-the-landing-shows-the-desktops-work-in-steps-and-says-where-everything-is-kept.md)
  — the landing is the sentence and Download, the desktop's work in four
  steps drawn in HTML over the browser's own scroll, where everything is
  kept, and Download again; amends 0358 and 0361; accepted, built
- [0459](./adr/0459-every-fast-gate-runs-on-every-pull-request-and-a-change-selects-suites-by-its-paths.md)
  — every module's fast gate runs on every pull request and the module
  graph is gone; a change selects suites by its paths; amends 0448;
  accepted; which slow checks wait is 0488's
- [0452](./adr/0452-the-phone-app-signs-a-person-in-from-its-own-screens.md)
  — the phone app signs a person in from its own screens at
  `POST /v1/auth/app/session`, only for a client registered `inApp`,
  calling what the web's sign-in calls; accepted, built
- [0453](./adr/0453-an-accounts-ways-to-sign-in-change-under-a-lock-of-its-row-and-a-session-is-made-only-while-the-way-it-came-by-is-there.md)
  — a person's ways to sign in change under a lock of the user's row, a
  session is written only while the way it names is there, and a proven
  sign-in with no account is held; supersedes 0359 on where the hash of
  a verified address is kept; accepted, built
- [0455](./adr/0455-a-signed-in-visitor-opens-on-an-organizations-home-and-home-draws-three-groups.md)
  — `/console` opens the caller's only or last organization, and Home
  draws what waits for them, what the bots did and the documents that
  changed last, each left out when empty; amends 0358; accepted
- [0456](./adr/0456-the-policy-service-renames-and-stops-a-stored-policy-and-answers-several-actions-at-once.md)
  — the policy service renames and stops a stored policy, lists what
  each says, reads one policy's writes, and answers up to 20 actions by
  what is stored, naming the policies to their readers; amends 0430;
  accepted
- [0457](./adr/0457-a-persons-photo-is-drawn-again-by-the-server-and-read-by-those-who-share-an-organization.md)
  — a person's photo is one square picture drawn again by the server at
  512 pixels, kept in the Cowork file store and read by those who share
  an organization; accepted
- [0458](./adr/0458-a-devices-spent-refresh-token-is-taken-once-more-within-a-minute.md)
  — the refresh token a device's last refresh spent is taken once more
  within a minute, by the same key and only while the next one is
  unspent; amends 0370; accepted, built
- [0460](./adr/0460-the-chat-with-a-pcs-bots-is-served-by-a-server-of-its-own-and-its-session-is-a-kind-that-only-the-remote-routes-read.md)
  — the chat with a PC's bots is served by `garam chat`, its session is a
  kind that only the remote routes read, and a sign-out elsewhere reaches
  it by a value given for one use; superseded by 0468
- [0461](./adr/0461-the-phone-apps-session-asks-for-the-deletion-of-its-account.md)
  — `/v1/me/deletion` takes the phone app's device session beside a
  browser's, its sign-in's ten minutes not renewed by a refresh; amends
  garam ADR-0420 decision 2; accepted, built
- [0462](./adr/0462-a-list-answers-a-documents-rule-as-choices-and-names-the-resource-a-rule-is-on.md)
  — a list answers a document's rule its choices without its body, and
  every guardrail and permit the resource its head names; amends 0456
  decision 1; accepted, built
- [0463](./adr/0463-a-parsed-policy-is-kept-past-its-request-and-a-permission-check-asks-in-one-batch.md)
  — the policy service keeps what a written policy parsed to, by its
  whole body and within a bound, and `checkPermissions` asks what `Check`
  alone decides in one batch; accepted, built; supersedes in part 0402
  (decision 1) and 0171 (decision 5)
- [0464](./adr/0464-a-list-says-what-a-sharing-settings-rule-covers-where-choices-cannot.md)
  — a list says who a page-only share, a listed-only page and a bot's
  home cover, read by writing the setting again; amends 0462 decision 2;
  accepted, built
- [0466](./adr/0466-the-screens-that-manage-an-organization-are-the-garam-console-a-menu-apart-from-the-work-apps.md)
  — the screens that manage an organization are the garam console, a
  menu apart from the work app's, offered to whoever manages it;
  supersedes in part garam ADR-0427 (decision 1, the web) and amends
  0387 decision 6; accepted, amended by 0474, built
- [0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
  — garam's side of garam ADR-0475: every table has one owner in a list
  a test reads, and a service imports the base and never the other way;
  a task's head and text are sealed apart under the organization's space
  key, and its people decide who reads it; one table of Inbox rows, each
  what came and never changed, and a service's events taken once each; a
  switch for each service; an erasure ends with every service's answer;
  an organization's tasks are moved once, with the page's ID and only
  the people who could read the page, the page untouched and a way back
  until a task changes; supersedes 0381, and 0383, 0395, 0422 and 0434
  in part; amended by 0475, 0476, 0479 and 0492; accepted, not built
- [0468](./adr/0468-employees-reach-their-bots-from-the-desktop-and-phone-apps-and-no-browser-is-a-device.md)
  — employees use the desktop and phone apps: the web chat is removed
  and no browser becomes a device; supersedes 0460; accepted, built
- [0469](./adr/0469-a-change-to-a-screen-runs-the-browser-suites-before-the-merge.md)
  — a change to a screen of the console or the site runs the browser
  suites before the merge; amends 0448; superseded by 0488
- [0470](./adr/0470-a-task-keeps-a-row-for-each-change-that-says-who-made-it-when-and-to-which-parts-and-no-word-of-it.md)
  — `task_changes`: a row for each write that raises a task's version,
  with who, when and which parts and no word of it; it goes with the
  task, is for who may read that task, and has no operation yet; a task
  moved out of a page begins with a writer that is not known; adds to
  0467; accepted, not built
- [0471](./adr/0471-a-bots-read-of-its-organization-is-a-row-for-one-message-that-its-token-names-and-opens-two-reads-of-names-roles-and-teams.md)
  — garam's side of the first step of garam ADR-0478: a bot's read is a
  row for one message of its owner's, where the owner turned it on, and
  its token names the row, as an errand's does; two reads made for it
  answer names, roles and teams, and no other route that manages takes a
  bot's token; the owner and the bot are asked at each; each request is
  recorded and goes after 90 days; superseded by 0473, never built
- [0472](./adr/0472-the-server-takes-and-answers-no-name-of-a-pc-bots-work.md)
  — no name of a PC bot's work is taken or answered; its two tables stay
  one release, sealed again and deleted as before; supersedes 0418 in
  part; accepted, built
- [0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
  — garam's side of garam ADR-0480: the managing routes read a session
  or a bot's delegated token by one function; who gives a role, a place
  in a team or a permit is asked for it, with a bot's owner, and nobody
  loosens a guardrail that is on them; for an organization's bot who
  asked is asked too; actions that opened several things are divided,
  and what is stored is asked as before; past 30 changes an hour a
  person is asked; the question and the write are one step under the
  organization's lock, and taking a right away does not wait; a secret
  is kept 24 hours for a person to fetch; `org_changes` is one table of
  every change, put in place in two releases, and a change is undone
  from its line; `listAccessLog` merges it with the policy service's
  writes and denials, by who, kind, result and period; supersedes 0471;
  amends 0201, 0241, 0382, 0392, 0393 and 0436; amended by 0475;
  superseded in part by 0497;
  accepted, built in part
- [0474](./adr/0474-the-garam-console-has-a-frame-of-its-own-and-is-in-english-until-a-person-chooses.md)
  — a console screen is drawn in a frame of its own, with a bar, a menu
  in three groups and a breadcrumb, and no way back to the app; it is in
  English until the person chooses, whatever the browser says; amends
  0256 and 0466; accepted, built
- [0475](./adr/0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
  — garam's side of garam ADR-0481: a bot's run is a row that says who
  asked, whether outside words are in it and what it is on, named by the
  claim `bot_run` and read at every request; the mark on tasks,
  comments, messages, pages and memory only rises; who asked is asked at
  every operation; one function over the Inbox's rows starts a cluster's
  bot, handed out by `pollBotChat`; limits counted in the database,
  switches and stops; automations and waits of a cluster's bot; amends
  0360, 0467 and 0473; amended by 0477, 0478 and 0496; accepted, the runs
  of a chat turn and of an owner's own, the mark of outside words and the
  start of a bot on what it was given built; superseded in part by 0502
- [0476](./adr/0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
  — garam's side of garam ADR-0482: an organization's domain is proved
  by a random value of garam's in its DNS, a row for each connecting,
  looked at every hour, and what the mail service says of it opens
  nothing; raw email comes from one port, whose first adapter is Amazon
  SES with a bucket and a queue, is sealed under the organization's
  space key and then deleted there, and is filed by who had the address
  as it arrived; the sender is known by a signature garam checked; who
  reads is a row and not a role; one function judges each send from its
  run, and the port that sends takes the row of an address and no text
  for it; limits both ways, and a stop for one organization; the email
  stays the organization's; amends 0359, 0385, 0393 and 0467; amended by
  0477 (its Errata); accepted, not built
- [0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
  — garam's side of garam ADR-0483: a provider has an MCP server or
  hosts, and one with a server is called by garam-server alone, its token
  handed to no gateway; a row says which bot was given a connection and
  whether it asks, and one table who answers for a bot, for its email too;
  one function decides each call, and a rule on the connection holds for
  each of its tools; a call that is no read is a row, handed over once by
  one press and never again by itself; what a service answers is outside
  words, and marks; arguments and answers are sealed and go after 30 days;
  amends 0475 and 0476; amended by 0478; accepted, built in part (#611:
  a provider with an MCP server, the port that calls it, its adapter,
  the tools' list and the call limit; #613: the console's connecting
  and a bot's connectors)
- [0478](./adr/0478-garams-slack-app-commits-a-signed-event-before-it-answers-links-a-member-by-slacks-own-sign-in-posts-through-the-one-function-of-calls-and-deletes-what-it-read.md)
  — garam's side of garam ADR-0485: an event of the Slack app is taken by
  its signature, committed before the 200 and kept once; a member is
  linked by Slack's own sign-in from their session; one function says
  what a message is, and a member's call is a row of the bot's Inbox;
  posts go through ADR-0477's function, as plain letters; one function
  gives a channel's name, a private one's to who is in it alone; every
  kept word has a time to go from the start, 3 days at most, and the
  conversation goes with the first of them; the app's permissions are one
  table; amends 0413, 0475 and 0477; amended by 0485; accepted, built in part (#631 and
  #632: the app as a connection of one workspace, its events by their
  signature, and a member's link)
- [0479](./adr/0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)
  — garam's side of garam ADR-0484: an owner who just signed in, in a
  browser, prepares and downloads one sealed file of the organization,
  for 3 days, made from the list of tables, which says of each whether it
  is in it; each package writes its own part, and every owner and
  administrator is told in the transaction of the act; each piece asks
  anew; garam's staff read by `GET` routes of their own, refused without
  an owner's grant that has an end, with a line committed before each
  answer, and offered only where no person can open the root key or write
  to a database; what is in plaintext today is sealed first; amends 0379,
  0385 and 0467; added to by 0480; accepted, not built
- [0480](./adr/0480-an-orders-words-stay-with-its-maker-as-who-placed-it-is-erased-and-every-copy-of-a-sealed-word-is-sealed.md)
  — as an account is erased, what stays of its orders is sealed again
  under the maker's key; the log of what is declared for clusters' bots is
  sealed with the declarations, and an order's request and result, and the
  item that carries them, with its messages; names and an order's files
  are not; adds to 0479; accepted, built
- [0483](./adr/0483-a-members-call-from-slack-starts-a-bot-before-a-real-workspace-has-answered-and-one-whose-event-leaves-out-who-it-is-of-starts-nothing.md)
  — the part of the Slack app that starts a bot merges before the answers
  of a real workspace too, and an event that does not say itself whose
  workspace it is of, or whether the channel is shared, starts nothing;
  amends 0485; accepted, built
- [0485](./adr/0485-garams-slack-app-is-turned-on-for-a-company-once-a-workspace-of-garams-own-has-answered-what-slacks-documents-leave-out.md)
  — the Slack app's code merges before the answers of a real workspace;
  `slackApp` is for garam's own test organization until each is written,
  and a call from Slack starts a bot only after two of them are; amends
  0478; amended by 0483; accepted
- [0486](./adr/0486-a-bots-answer-ends-its-chat-turn.md)
  — `replyBotChat` completes the turn it answers, so one that has its
  answer is not handed out again to a bot that stopped or was cut off;
  amends 0360; accepted, built
- [0487](./adr/0487-a-member-is-added-on-one-page-which-shows-the-invitation-link-it-made-until-the-page-is-left.md)
  — a member, a person or a bot, is added on `…/members/add`; the
  invitation link is shown there and held until the page is left, and
  the members page offers none; `…/agents/new` opens its Bot side where
  a cluster hosts bots; supersedes 0357 in part; amends 0354 and 0359;
  accepted
- [0488](./adr/0488-the-merge-queue-runs-the-whole-set-once-on-the-commit-that-lands.md)
  — a pull request runs every fast gate and nothing slower, `dev`'s
  merge queue runs the whole set on the commit that lands, and the push
  after it runs nothing again; supersedes 0448 and 0469; accepted, built
- [0489](./adr/0489-the-api-pod-is-given-150-seconds-after-its-prestop-for-the-calls-of-connected-services-under-way.md)
  — `serve api` waits 125 s at most for the calls of connected services
  under way as it stops, and not at all where there are none; the api
  pod's grace period is its preStop and 150 s; supersedes in part 0408;
  accepted, built
- [0490](./adr/0490-each-serve-api-takes-four-emails-at-once-of-which-one-organizations-are-two-at-most.md)
  — a `serve api` takes four emails at once, one organization's two at
  most, so that a sender's slow name servers hold up no one else; amends
  0476; accepted, built
- [0491](./adr/0491-a-message-or-a-chat-turn-wakes-its-bots-held-poll-as-it-is-stored-and-the-poll-reads-again-every-five-seconds-besides.md)
  — the store of a message or a chat turn announces its bot, which wakes
  the polls held on it in every process; a poll reads again within five
  seconds besides, for a lease that ran out; amends 0013, 0194 and 0360;
  accepted, built
- [0492](./adr/0492-the-errands-read-and-let-rows-lose-their-two-foreign-keys-with-the-tasks-errands-and-triggers-hold-what-the-keys-held.md)
  — `cowork_errand_reads` and `cowork_errand_pages` lose their foreign
  keys in the migration that adds the errands of tasks, and triggers
  delete and refuse what the keys did; amends 0467 decision 16;
- [0493](./adr/0493-what-a-send-that-did-not-go-said-is-deleted-thirty-days-after-it-ended.md)
  — what a refused, lapsed or failed send said is deleted 30 days after,
  and the send stays as a record; amends 0476; accepted, built
- [0497](./adr/0497-a-membership-change-passes-only-where-every-guardrail-is-on-its-parties-just-as-before.md)
  — a change of who is in what passes only where each `forbid` that may
  match a party is on them just as before; supersedes in part 0473;
  accepted, built
- [0494](./adr/0494-an-organization-made-from-the-release-that-moves-tasks-is-marked-moved-and-one-whose-rules-no-rule-of-tasks-says-is-not-moved.md)
  — an organization is marked moved in the statement that makes it, and
  one whose rules forbid documents widely is not moved until an operator
  passes it, and one that holds tasks of before only where an operator
  turns it on; amends 0467; superseded by 0499
- [0495](./adr/0495-a-mention-in-a-pages-body-is-asked-about-as-the-inbox-takes-it-and-a-share-tells-those-named-alone.md)
  — the reader of a body mention or a share is asked about as the event
  is taken, a share tells those it names alone, an event that got no
  answer is not set aside, one set aside holds back its reader alone, and
  the move's mark is stated; amends 0467; accepted, built
- [0496](./adr/0496-a-write-that-words-a-task-adds-its-writer-to-the-runs-on-it-in-the-writes-transaction-and-a-person-confirms-the-version-they-saw.md)
  — a run says its task; a write of a task's words or a move that gives
  it adds whom it is made for to the runs on it; `confirmTask` keeps who
  saw which version; amends 0475; accepted, built in part
- [0499](./adr/0499-no-task-of-before-is-moved-and-every-organization-is-marked-moved.md)
  — no task of before is moved: every organization is marked moved, the
  move is removed, and the old operations and tables go after; supersedes
  0494, and 0467 in part; accepted, not all built
- [0500](./adr/0500-an-automation-of-a-clusters-bot-is-one-sealed-row-that-the-bot-makes-off-and-its-maker-turns-on-in-the-press-of-its-card.md)
  — an automation of a cluster's bot is one sealed row its maker alone
  reads; the bot makes it off at a turn of theirs and the press of its
  card turns it on; accepted, built
- [0501](./adr/0501-a-person-writes-to-another-by-themself-where-message-send-is-asked-on-the-organization.md)
  — the system policy lets a person with no actor send
  `message.send` on the organization, to write to one of its people;
  supersedes 0374 in part; accepted, built in part
- [0502](./adr/0502-which-guardrail-says-who-may-give-a-bot-work-is-read-from-its-text.md)
  — no GRN of a bot's guardrail is kept: which one says who may give it
  work is read from its text; supersedes 0475 in part; accepted, built
- [0503](./adr/0503-garam-server-keeps-no-request-to-a-pc-and-hands-it-to-an-open-stream-with-one-row-for-presence-and-the-hours-count.md)
  — a request that a PC show its approval code travels as a notification
  and is kept nowhere; one table holds that a PC with remote use off is
  there and when a PC was asked within the hour; accepted, built
- [0507](./adr/0507-a-page-with-a-scope-of-its-own-hangs-from-the-organization-in-the-policy-tree-and-the-feed-shuts-a-page-before-it-moves-it-and-opens-it-last.md)
  — a page with a scope of its own hangs from the organization in the
  policy tree, and one that follows from the page above it; only who
  manages a narrowed folder opens a page past it, and who wrote a page
  that follows keeps it; the feed puts restrictions on first and takes
  them off last; supersedes 0373 in part; accepted, the order of the
  feed built
