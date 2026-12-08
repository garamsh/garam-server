# ADR 0196: garam's connectors are the module connector/, tagged and released on their own, and interface 4 is garam's lib/cluster-connection

> Status: accepted; superseded in part by ADR-0210 and by
> [ADR-0218](./0218-garam-absorbs-garam-bot-under-bot-and-the-daemon-boundary-becomes-a-module-boundary.md)
> (garam-bot's repository and its released `api` tag)
> Date: 2026-11-29

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

The pair of garam-bot ADR 0051, drafted for the garam-bot PM's task of
2026-11-29. garam is read at `033c36d59e6bc63bcc52ba5598b0ec6bbbb44088`,
and garam-bot at `45d42afc86bd3dbb3a358c6f18ef2ec0d05302f7`.

## Context

sauce set the repositories on 2026-11-29 (`garamsh/discussions`
discussion 6, comment 19996871): garam-bot holds everything that runs
bots without garam; garam holds the server, the console, the desktop
app, and garam's connectors for a cluster and a PC, "released
separately, as their own module with their own tags"; garam-bot must not
know garam. The move comes after goal 3 (garamsh/naru#378) and goal 4
(garamsh/garam-bot#1256).

What exists:

- **The cluster connector is garam-bot's.** `operator/cmd/connector` in
  garam-bot registers a cluster as an instance of `garam-bot-connector`
  (ADR-0192), long-polls its declarations (ADR-0187), reports
  (ADR-0188), and exchanges each placed bot's token (ADR-0190,
  ADR-0191). It ships as `garam-bot/operator-connector`.
- **Interface 4 is held in garam-bot**, at
  `api/cluster-connection/v1alpha1/`. garam vendors its `openapi.yaml`
  at `platform/api/cluster-connection/v1alpha1/`, pinned by
  `CLUSTER_CONNECTION_PIN` in `platform/Makefile` and held by
  `check-vendor` (ADR-0186). garam is its only server, and garam's
  connector its only production client.
- **garam's modules.** A root folder is an executable unit, and a
  library sits under `lib/`, required by `replace` and never tagged
  (ADR-0132). `go.work` names `platform/`, `garam-cli/`, `cowork/` and
  each library. `tooling/ci/modules` lists the modules `make affected`
  selects among. `platform/go.mod` requires
  `github.com/garamsh/garam-bot/api` at a pseudo-version.
- **garam's release.** `release.yml` runs on a `v*` tag and publishes
  garam's five images, and every pull request but a promotion is
  squash-merged (`docs/convention/git.md`).
- **A bot's messages.** A bot's process long-polls `pollBotMailbox` at
  the machine listener (ADR-0194). garam-bot ADR 0051 gives it
  garam-bot's interface 11, the message source, in place of it.

## Decision

1. **garam's connectors are one module, `connector/`,** a root folder
   and an executable unit under ADR-0132,
   `github.com/garamsh/garam/connector`.
   - **`connector/cmd/cluster`**, the cluster's connector, as
     garam-bot's `operator/cmd/connector` does it without garam-bot's
     place server: registration, key custody and rotation, the
     declaration feed and its apply through the kube API, reports, the
     bot-token exchange, and interface 6 to the Bots of the `garam`
     controller binding.
   - **`connector/cmd/host`**, the connector of a PC and a naru-host
     place: a service beside `garam-bot daemon`, reaching it through the
     daemon's local API alone (garam#2134). It ships with the PC app and
     the naru-host package, not as an image.
   - **What it requires.** `lib/cluster-connection` and `lib/grn` by
     `replace`, as `platform/` requires `lib/`; from garam-bot,
     `github.com/garamsh/garam-bot/api` at a released `api/vX.Y.Z` tag,
     and no other garam-bot module.
   - **`go.work` names it,** and `tooling/ci/modules` lists it with
     `lib/cluster-connection` and the local stack it runs its suites
     against.

2. **Interface 4 is garam's, at `lib/cluster-connection/`:** a library
   module holding its specification, its `openapi.yaml`, its server and
   client suites and its reference server, copied from garam-bot's
   `api/cluster-connection/`.
   - **It is authoritative** for the wire and the behaviour. The
     platform serves the paths under `/cluster-connection/` from it
     directly, and `platform/api/cluster-connection/`,
     `CLUSTER_CONNECTION_PIN` and `check-vendor` go. This supersedes
     ADR-0186 from garam#2133.
   - **Its versions** are the specification's own, `v1alpha1` and the
     `v1alpha2` garam-bot's goal 5.2 widens to a place, each a directory
     with its `SpecRelease`. The library is untagged, as every `lib/`
     module is, since its only clients are in this repository.
   - **Both sides run its suites:** the server suite against the
     platform, and the client suite against `connector/cmd/cluster`.

3. **The connector is tagged and released on its own.**
   - **Tags** are `connector/vX.Y.Z`, the module's own semver, apart
     from garam's `vX.Y.Z`. A pre-release is `connector/vX.Y.Z-dev.N`.
   - **`.github/workflows/connector-release.yml`** runs on a
     `connector/v*` tag alone and publishes the image `garam/connector`
     and the chart `garam-connector` to `garam/charts/garam-connector`,
     by digest. `release.yml`'s `v*` does not match a tag with a `/`, so
     neither workflow runs on the other's tag.
   - **The chart** installs garam's connector and the `garam` controller
     binding, and depends on garam-bot's `garam-bot` chart at a pinned
     version, with garam-bot's images by digest.
   - **Its own release family.** A `connector/v*` release moves no garam
     image, and garam's release moves no connector.

4. **What it pins from garam-bot, and how a pin moves.**
   - **Pinned:** `github.com/garamsh/garam-bot/api` at a released tag,
     in `connector/go.mod` and `platform/go.mod`; the `garam-bot`
     chart's version and its images' digests in the connector's chart.
   - **A pin moves by pull request,** Dependabot's or a person's, and
     merges only when the suites below pass against it.
   - **The suites,** imported from the pinned `api` module: interface
     6's server suite against the connector, and interface 11's server
     suite against the platform (garam#2132). A kind run installs the
     connector's chart with the pinned `garam-bot` chart against the
     local stack.

5. **The import is a copy at a named commit.** One pull request copies
   garam-bot's `operator/garam-connector/` tree to `connector/` and
   `api/cluster-connection/` to `lib/cluster-connection/`, and its
   squash commit names the garam-bot commit it copied by its full SHA.
   Carrying the history in would need a merge commit, which `git.md`
   admits for a promotion alone, and garam-bot keeps that history.

6. **The order,** after goals 3 and 4 and after garam-bot's split
   (garam-bot#1368):
   1. garam#2132: interface 11 and each message's result at the machine
      listener;
   2. garam#2133: the import, the release workflow, the modules table
      and the kind run;
   3. garam#2134: `connector/cmd/host`, after garam#2133 and the
      daemon's local API (garam-bot#1234).

   aurora's repositories and roles for `garam/connector` and its chart,
   and the trust of `connector/v*`, come before garam#2133's first tag
   (garam-bot ADR 0051 §For Ian).

## Consequences

- garam releases its connector when garam's side changes, and a garam
  release never waits on a connector release.
- Interface 4 changes in one repository with both its implementations,
  and its reference server stays the second server.
- garam depends on garam-bot's `api` module and chart at released
  versions, and reaches a garam-bot change only through a pin that
  passes its suites.
- The connector's history before the import is read in garam-bot.

## Signs the decision was wrong

- A connector release keeps needing a garam release in the same week, so
  the connector belongs in garam's release family.
- The connector needs garam-bot code outside its `api` module, so the
  seam garam-bot ADR 0051 draws is in the wrong place.
- A second client of interface 4 appears outside garam, so the library
  needs tags of its own.
