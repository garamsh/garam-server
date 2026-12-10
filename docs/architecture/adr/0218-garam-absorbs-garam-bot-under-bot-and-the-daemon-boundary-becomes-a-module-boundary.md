# ADR 0218: garam absorbs garam-bot under bot/ and the daemon boundary becomes a module boundary

> Status: accepted
> Date: 2026-12-08

The owner's direction of 2026-12-08 (sauce). Reverses the 2026-11-24 and
2026-11-29 directions that kept garam-bot a repository of its own
(`garamsh/discussions` discussion 6, comments 19852665 and 19996871;
ADR-0185 §Context, ADR-0196 §Context), and supersedes ADR-0217
decision 4 and ADR-0196 decision 1's released-tag requirement.

## Context

- **garam-bot holds everything that runs bots without garam.** Its root
  module is the runtime and `garam-bot daemon` (interface 12's server);
  `api/` is the published interfaces; `operator/` is the Kubernetes
  operator and the cluster connector. garam reaches the daemon through
  interface 12 alone, and garam-bot reaches garam through the
  interfaces its connectors serve (garam-bot ADR 0051).
- **The split across repositories was the owner's, not the code's.**
  garam-bot was released, tagged and tested on its own (`vX.Y.Z`,
  `operator/vX.Y.Z`, `api/vX.Y.Z`), and garam consumed its `api` module
  at a released tag. ADR-0217 pinned the daemon's package build to the
  `github.com/garamsh/garam-bot` module, so a garam release carried a
  daemon built from another repository.
- **One change crosses the boundary today.** The host connector, the
  desktop app and the daemon ship together (ADR-0217) and speak
  interface 12; a change to that interface moves a workflow, a write
  and a read across two repositories, two tag namespaces and two CI
  runs.

## Decision

1. **garam-bot merges into garam under `bot/`, with its history.** The
   commits are kept: the tree is filtered with `git-filter-repo`,
   dropping `research/` and moving every other path under `bot/`, and
   merged into garam's `dev` with `--allow-unrelated-histories`. The
   archived garam-bot repository keeps `research/` and is left
   read-only.
2. **The modules take garam's paths.** `github.com/garamsh/garam-bot`,
   its `operator` and its `api` become `github.com/garamsh/garam/bot`,
   `github.com/garamsh/garam/bot/operator` and
   `github.com/garamsh/garam/bot/api`. `go.work` names the three, and a
   garam module that imports `bot/api` requires it by a `replace` to
   the folder, as the modules under `lib/` are wired (ADR-0132).
3. **The daemon's API boundary becomes a module boundary.** Code under
   `bot/` imports no garam package outside `bot/`, and garam code
   outside `bot/` imports `bot/api` and no other `bot/` package. This
   is garam-bot ADR 0051's "garam-bot does not know garam" as a rule
   a check enforces (`tooling/ci/bot-boundary.sh`), not a repository
   wall. garam-bot ADR 0051's versioned seams stand where they were:
   interface 12 and the interfaces the connectors serve.
4. **One CI per domain.** `bot/` keeps its own workflows, path-filtered
   to `bot/**`, and garam's `ci.yml` never selects it
   (`tooling/ci/affected.sh` excludes the three modules from the module
   table, so a change under `bot/` selects no garam module and no garam
   module is said to depend on `bot/`). Release tags are namespaced:
   `bot/vX.Y.Z` for the images, `bot/operator/vX.Y.Z` for the
   operator's, `bot/api/vX.Y.Z` for the API module.
5. **One tree, two documents.** `bot/AGENTS.md` and
   `bot/docs/` govern work under `bot/`; garam's `AGENTS.md`,
   `docs/convention/` and `docs/architecture/` govern the rest. A new
   ADR under `bot/docs/architecture/adr/` keeps garam-bot's numbering;
   a garam ADR uses garam's sequence.

## Consequences

- A change to interface 12, the connector or the daemon lands in one
  repository, one pull request and one CI run, which is what ADR-0210
  and ADR-0213 (interface 12) were paying for across two.
- The daemon's package is built from the tree a garam release tags, so
  `make package` no longer fetches the module ADR-0217 pinned: it
  builds `bot/cmd/garam-bot` from `bot/`. Nothing derives the daemon's
  packaging from a version, so a change to `bot/packaging/` reaches the
  bundle with the next build rather than the next tag.
- garam carries garam-bot's dependencies, images and suites. `bot/` is
  the tree that runs bots without garam, so it drags its own toolchain
  (Docker for the workspace images, `kind` for the operator e2e) into a
  repository that also builds the server.
- The push role and the ECR repositories keep their `garam-bot` names
  and the tag namespaces change to `bot/…`. The IAM subject that trusts
  the tag push lives in `garamsh/aurora` and names the old repository
  and namespace, so no release publishes until it moves.
- garam-bot's `.github/` is not carried (`bot/.github` is removed).
  Its CODEOWNERS, issue templates and pull request template are
  replaced by the root ones, whose owners and fields govern a `bot/`
  change as they do any other. Its `dependabot.yml` is replaced by
  nothing yet: the root `.github/dependabot.yml` names no `bot/`
  directory, so the three Go modules, the docker directories and the
  actions it listed under `bot/` get no bump proposals until the PM
  adds them (`.github/` is the PM's).
- `bot/` checks run in `bot-ci.yml`, which also calls the operator's
  workflows, so `bot-ci / bot-ok` is the one check that can be
  required for `bot/`. A change to `bot/api` also selects the garam
  modules that require it (`tooling/ci/affected.sh`), and
  `tooling/ci/bot-boundary.sh` fails an import or a `go.mod` require
  that crosses the boundary in either direction.
- garam-bot's `research/` is not carried. It stays in the archived
  repository.

## Signs the decision was wrong

- A change that crosses the boundary still needs two repositories: the
  module rule forces a seam an in-tree change could keep, or a garam
  module needs a `bot/` package other than `bot/api`.
- The two CI domains fight: a change under `bot/` runs garam's suites,
  or a garam change runs the bot's, because an edge reappears between
  the tables.
- The merged tree's `bot/` diverges from the archived repository's
  conventions, so a worker follows `bot/AGENTS.md` for a rule garam's
  `docs/convention/` has since changed.

## Errata

- 2026-12-10 — §Consequences says garam-bot's `dependabot.yml` is
  replaced by nothing yet. #2335 falsified that: the root
  `.github/dependabot.yml` now has a docker entry for `bot/build`,
  `bot/operator`, `bot/operator/build` and
  `bot/operator/test/e2e/connector`, and a gomod entry for `bot/`,
  `bot/api` and `bot/operator`. The root github-actions entry reads the
  actions under `.github/workflows/`. No decision changes.
