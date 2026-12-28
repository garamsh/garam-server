# Structure

The shape garam is partitioned into, what may reference what, and when a
new boundary is earned.

## Contents
- The shape
- Services
- Boundaries and dependency direction
- Where the composition root lives
- When a new boundary is earned
- Decisions this rests on
- Open questions

## The shape

garam is divided by subject matter — one folder per domain, feature or
bounded context. What composes several boundaries is not itself one of
them.

The division is what *Fundamentals of Software Architecture* (Richards
and Ford, 2020) calls domain partitioning, against the technical
partitioning a layered system uses. *Domain-Driven Design* (Evans, 2003)
names the same boundary Bounded Context.

Nothing here states what goes *inside* a boundary, or how the system is
deployed. The first divides by stack, not by architecture, and a
boundary owns whichever parts it needs; the second is a separate
decision, and the same partitioning serves one deployable or many.

## Services

**The tree is laid out as this section states.** The platform's module
is `platform/`, and its server binary is
`platform/cmd/garam`
([ADR-0125](./adr/0125-the-repository-is-a-monorepo-of-services-laid-out-by-responsibility.md),
[ADR-0132](./adr/0132-a-root-folder-is-an-executable-unit-named-service-surface-and-code-libraries-sit-under-lib.md)).
Beside it:

- **`lib/errorx/` and `lib/grn/`**, a library module each, created
  because a second module needed them. The platform's
  module requires them through a `replace` to their folders and
  imports them directly.
- **`lib/platform-sdk-go/`**, the Go client generated from
  garam's `api/openapi.yaml` (`lib/platform-sdk-go/machine` is the
  platform module's second client, generated from
  garam's `api/machine.yaml` for a caller of the machine listener),
  **`lib/policy-sdk-go/`**, the Go client
  generated from `policy/proto` that the platform feeds the policy
  service through and a service is to ask it through (ADR-0140), and
  **`garam-cli/`**, the one client CLI
  built on them ([cli.md](./cli.md),
  [ADR-0133](./adr/0133-garam-is-the-one-client-cli-and-carries-every-services-commands-from-garam-cli.md)).
- **`lib/session/`**, the person's session with the platform: the
  credentials file, the device grant and the refresh, which
  `garam-cli/` and `garam-desktop/` both link (ADR-0120, ADR-0202).
- **`policy/`**, the policy service's Cargo workspace (ADR-0130): its
  contract, its schema, its system tier, its crates, its migrations and
  its binary. Its image runs in the local stack, the chart deploys it,
  and a release publishes it.
- **`connector/`**, built in part: garam's connectors, one module,
  `github.com/garamsh/garam/connector`. It holds no PC's connector
  (garam ADR-0331, [ADR-0349](./adr/0349-the-platform-deletes-the-pc-places-the-desktop-registered-and-keeps-every-instance-route-for-clusters.md));
  the cluster's (`cmd/cluster`) is not built
  (#2133), nor are its tags `connector/vX.Y.Z` and their
  `connector-release.yml`, apart from garam's `vX.Y.Z`. It requires
  `bot/api` through a `replace` to `bot/api` and no other `bot/` module
  ([ADR-0196](./adr/0196-garams-connectors-are-the-module-connector-tagged-and-released-on-their-own-and-interface-4-is-garams-lib-cluster-connection.md),
  [ADR-0210](./adr/0210-the-host-connector-starts-the-module-connector-before-the-import-on-garam-bots-cluster-connection-release.md)).
- **`bot/`**, garam-bot's tree, merged with its history (ADR-0218): the
  runtime and `garam-bot daemon` (the root module
  `github.com/garamsh/garam/bot`, interface 12's server), the published
  interfaces (`bot/api`, tagged `bot/api/vX.Y.Z`) and the Kubernetes
  operator and cluster connector (`bot/operator`, tagged
  `bot/operator/vX.Y.Z`), whose images release under `bot/vX.Y.Z` and
  `bot/operator/vX.Y.Z`. It keeps its own `AGENTS.md`, its own `docs/`
  and its own workflows, imports no garam package outside `bot/`, and
  is imported by garam through `bot/api` alone.
- **`lib/cluster-connection/`**, not built (#2133): interface 4, its
  specification, `openapi.yaml`, suites and reference server, a
  library the platform and the connector require (ADR-0196); until
  then the connector takes interface 4 from `bot/api`
  (ADR-0210).
- **`go.work`** at the root, naming `platform/`, `garam-cli/`,
  `connector/`, `bot/`, `bot/api/`, `bot/operator/` and
  each Go library under `lib/`. Every Go entry point in the `Makefile`
  covers every module it names.

Above the boundaries inside garam sits a coarser unit: the service.
Each top-level folder is one service or one supporting
responsibility, and the boundaries this document describes from here
on are boundaries inside a service.

- **A top-level folder is one responsibility**, of one of three kinds
  ([ADR-0132](./adr/0132-a-root-folder-is-an-executable-unit-named-service-surface-and-code-libraries-sit-under-lib.md)):
  - **a service's own tree**, its server binary under `cmd/`:
    `platform/`. `policy/` is the Rust one, whose binary is to sit at
    `crates/server/` (ADR-0130);
  - **an executable unit named `<service>-<surface>`**: `platform-web/`
    (the console), `site-web/` (the site), `chat-web/` (the chat's
    pages, ADR-0460) and `garam-desktop/`
    (the desktop app, ADR-0202). The one client
    spanning services is named for the product, `garam-cli/`
    (ADR-0133);
  - **a supporting responsibility**: `lib/`, `tooling/`, `deploy/`,
    `packaging/` (the one-install bundle, ADR-0217) and `docs/`.
- **`lib/` holds code libraries, and no binary.** Each package in it is
  named for what it is and is linked by more than one unit:
  `lib/design/`, `lib/platform-sdk-ts/`, `lib/platform-sdk-go/`,
  `lib/policy-sdk-go/`, `lib/session/`,
  `lib/grn/` and `lib/errorx/`. A Go library is a
  module of its own, its package at the module root, as
  `docs/convention/stack-go.md` §1 lays out a module that ships no
  binary. No folder is a catch-all: there is no `shared/`, `utils/` or
  `common/`, and a package in `lib/` that one unit alone imports
  belongs to that unit.
- **An SDK is generated from its service's published API**, and a
  client unit reaches a server only through it.
- **A service's folder is created by its first pull request**, and not
  before.
- **A service owns its database.** No table is read or written by a
  service other than the one that owns it.
- **A service reaches another only through what that service
  publishes**: its API specification, or a library in `lib/`. Reaching
  into another service's `internal/` or its database is a
  defect, even where it builds.
- **Dependencies point toward `platform/`**, and none points back.
  `policy/` (ADR-0130, built in part) sits below it: the platform and
  every service are to call `policy/`, and `policy/` calls no service.
- **Services authenticate to one another with tokens `platform/`
  issues**, never by network position.
- **`platform-web/` and `site-web/` call only the services' public
  management APIs.**
- **Management and runtime endpoints are separate deployments.** The
  console and the services' management APIs are one kind; the machine
  listener and the model gateway are the other.
- **Workspaces are committed at the root.** `go.work` names every Go
  module and `pnpm-workspace.yaml` every web package, and the root
  holds no Go package.

## Boundaries and dependency direction

- **A boundary is the unit.** A boundary is a part of the system with
  its own identity: a domain, a feature, a bounded context. It owns one
  folder, named for its subject matter and never for a technical role,
  and that folder holds everything the boundary needs and nothing
  another boundary needs.
- **A boundary is reached only through what it declares public.**
  Everything else inside it is private, whether or not the language
  enforces it.
- **Reaching past the declared surface is a defect**, even where the
  language permits it and even where it works.
- **An aggregate exposes what it persists, and the field itself is the
  exposure.** A value a boundary's store writes and reads back is
  reachable through the surface that boundary declares, as an exported
  field on the aggregate. A persisted value no caller can reach is a
  defect and not an open point. **The write half is open because
  nothing stood behind it**: no method on any of these aggregates
  assigns a field, so there is no invariant for an accessor to protect,
  and whatever restores a stored row does it from outside the package
  ([ADR-0069](./adr/0069-the-aggregates-are-data-carriers-so-the-driver-leaves-the-domain-package.md)). That ADR supersedes ADR-0051's accessor and ends
  ADR-0066's reservation; an aggregate that does hold an invariant over
  its fields is not decided by it.
- **Of the ten domains #1083 covers, `platform/internal/ca` has since
  lost its store (ADR-0118), and three have converted.**
  `platform/internal/user`, `platform/internal/watch` and
  `platform/internal/org` keep their store in
  `platform/internal/<domain>/postgres/`, and `go list -deps` on each
  reports no `jackc/pgx`. `user` and `org` carry exported fields on what
  their stores persist; `watch`'s `Store` persists no aggregate, so it
  exported none. `platform/internal/machine` had no driver import to
  move. The other five — `bot`, `message`, `authz`, `operator` and
  `authn` — still import the driver into the domain package and keep
  their accessors until each follows in its own pull request (#1083), so
  the tree reads in two shapes meanwhile and the rule above is what both
  are measured against. `platform/internal/audit`, added after the ten,
  was written in the converted shape: its writer sits in
  `platform/internal/audit/postgres/`, and its one aggregate keeps
  accessors because it holds an invariant over its fields
  ([ADR-0106](./adr/0106-every-message-send-is-recorded-as-an-audit-event-in-the-transaction-of-its-outcome-and-garam-stays-the-only-route.md)).
- **A boundary reaches a sibling directly, through the surface that
  sibling declares**
  ([ADR-0047](./adr/0047-a-domain-reaches-a-sibling-through-its-declared-surface.md)).
  Nothing has to be lifted below both to let one reach the other, and a
  reference the sibling's surface does not name is the defect above
  however it is routed.
- **A decision of its own can still refuse one edge.** The permission
  above is general; where two boundaries are to stay independent of each
  other, an ADR says so and names them —
  [ADR-0003](./adr/0003-single-cli-topology.md) does that for the two
  services it separates.
  Another is decided and not built: the base and Cowork
  ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)).
  `platform/internal/document` imports the base, and no package of the
  base imports it or names one of its tables; a list says which package
  owns each table, and tests hold both.
- **Boundaries cooperate through `grn.GRN`, never through each other's
  concrete types.** Every boundary, and not only the ones that are
  domains
  ([ADR-0054](./adr/0054-the-concrete-types-rule-binds-every-boundary-not-only-a-domain.md)).
  A composing layer is outside it (§The shape) and holds the concrete
  types of what it composes.
- **Inside a boundary, declarations come first** and implementations
  depend on them — never the reverse. A file declaring a contract does
  not import the file that satisfies it.
- **Across boundaries, imports run from the specific to the general**: a
  composing layer imports the boundaries it composes, a boundary imports
  shared code, and neither direction reverses.
- **Composition stacks.** What composes several boundaries can itself be
  composed by something above it, and that does not make it a boundary
  reaching upward. The rule fixes the direction, not the number of
  layers.
- **Shared code sits below every boundary, never beside one.** What is
  extracted is extracted below the boundaries that need it; it never
  becomes a sibling folder no boundary owns.
- **A cycle between two boundaries means the split is wrong**, and so
  does a file that belongs in two of them. Break it by inverting one
  direction — the side that needs the behaviour declares the contract
  and the other implements it — or by merging them, or by extracting
  what both need into a third. What keeps a cycle out is that direction,
  held when the split is drawn, rather than a reviewer noticing one
  afterwards
  ([ADR-0047](./adr/0047-a-domain-reaches-a-sibling-through-its-declared-surface.md)).

## Where the composition root lives

- **The application has one composition site.** It is the one place
  that constructs concrete implementations, and it decides which
  implementation each declared abstraction receives.
- **Every other unit receives what it depends on and constructs none of
  it**, whatever the shape makes the unit — a domain, a layer, or an
  adapter.
- **The composition site stays thin.** It constructs and passes; it
  decides nothing else.

garam's composition root is `platform/internal/cli`, the package
`platform/cmd/garam/main.go` calls: the concrete types behind the seams
the domains declare are constructed there, and
`platform/cmd/garam/main.go` constructs nothing itself. The client
CLI's is `garam-cli/internal/cli`, on the same terms: its
`cmd/garam/main.go` executes the tree that package builds.

The rule is the three bullets above, and
`docs/convention/stack-go.md` §Project envelope states only which Go
file the site takes. That section puts it in
`platform/cmd/<binary>/main.go` unless a test outside
`platform/cmd/<binary>/` has to reach it, and in a package `main.go`
calls when one does. The paragraph below names the tests that reach it,
so `platform/internal/cli` is the file that section names for garam
([ADR-0094](./adr/0094-structural-rules-yield-only-to-what-a-framework-imposes.md),
[ADR-0098](./adr/0098-garam-syncs-the-convention-template-to-b29f0f1.md)).

**The environment is read in the composition root and nowhere else.**
Every name the module reads is declared in one block in
`platform/internal/cli/cli.go`, and the `envOr` beside it holds the only
environment read under `platform/internal/` and `platform/cmd/`, so what
the source reads is enumerable from those declarations rather than from
the spelling of the calls that read them. A second read there is the
defect this states, and `make -C deploy/charts chart-render` fails on
one rather than leaving it to a reviewer: it counts the reads under
those two trees and expects the one, because a name read outside the
block is one it cannot enumerate against the chart. The suites under
`platform/tests/` read `GARAM_TEST_DATABASE_URL` for themselves and are
outside both the rule and the count.

**The placement is what the in-process integration tests rest on.** Only
a test in its own directory can import a main package, which
`docs/convention/stack-go.md` §Project envelope states where it moves
the site out of `main.go`, and §7. Testing of that file designates
`platform/tests/` for the integration and E2E tests that wire multiple
domains
([ADR-0096](./adr/0096-garam-syncs-the-convention-template-to-f7de866.md)).
`platform/tests/integration/migrate_test.go` and
`platform/tests/integration/standalone_host_test.go` reach the shipped
command tree through `cli.NewRootCommand()`. Construction moved into
`platform/cmd/garam/main.go` is construction those two cannot reach:
what they exercise goes uncovered, or is rebuilt beside them as a second
copy of the wiring — and a copy does not fail when the shipped wiring
breaks.

**This section once recorded a divergence, and that record has ended.**
`stack-go.md` used to put construction in
`platform/cmd/<binary>/main.go` and nowhere else, and this section
recorded `platform/internal/cli` as diverging from it. #756 put the
question to the template, which answered it in
`garamsh/convention-driven-project@db3291285a9f89edf571a41bcdaee8528d77b021`
(#337). ADR-0094 adopts that answer, so the divergence record ends and
no question is left open.

## When a new boundary is earned

A concept earns its own boundary when all three hold:

- It has its own lifecycle, identity and vocabulary.
- Something outside it needs to depend on it.
- It has a surface that can stay stable while its inside changes.

A concern shared by three or more boundaries is extracted. One shared by
two stays with the boundary that owns it and is reached through its
declared surface — unless a boundary may not reach a sibling at all, in
which case it is extracted too. garam's side is the bullet above, so the
clause after the dash does not fire here: a concern shared by two is not
extracted on that ground. The boundary that owns a concern is the one
whose subject matter it is, and not the one the concern was extracted
from
([ADR-0052](./adr/0052-a-concern-is-owned-by-the-boundary-whose-subject-matter-it-is.md));
where no boundary's subject it is, the destination names nothing and the
concern stays below them.

A conversion to a wire format the boundaries already share is not a
shared kernel: a package holding it is depended on for the format, not
for each other's behaviour, so it does not couple the boundaries that
import it. What the format names — a wire type and the two directions of
its conversion — belongs to that package; anything that would choose a
behaviour rather than convert one does not.

## Decisions this rests on

- [ADR-0047](./adr/0047-a-domain-reaches-a-sibling-through-its-declared-surface.md)
  — domain partitioning is the shape garam takes, and a boundary reaches
  a sibling through the surface that sibling declares. That last point
  is the one this shape leaves contested and every project answers for
  itself; the ADR records which side garam took, what the other side
  produced here while it went unrecorded, and why the answer decides
  what counts as a defect rather than a preference.
- [ADR-0003](./adr/0003-single-cli-topology.md) — the two services stay
  independent of each other, which is the named exception the reach
  above allows for.
- [ADR-0051](./adr/0051-an-aggregate-exposes-what-it-persists.md) — an
  aggregate exposes what it persists. The shape above says a boundary is
  reached only through what it declares public and leaves to the project
  what must be in that surface; the ADR records which side garam took,
  the three aggregates that gave two answers while it went unrecorded,
  and why the answer decides what counts as a defect. Its first two
  decisions are superseded by ADR-0069 — the accessor it chose is now
  the field — and its third, that the `policies` field and column stay
  where they are, still stands.
- [ADR-0066](./adr/0066-no-aggregate-gains-an-exported-restore-path-to-satisfy-a-layout-rule.md)
  — no aggregate gains an exported restore path in order to satisfy a
  layout rule. Superseded by ADR-0069, on the condition ADR-0066 wrote
  for itself: it was contingent on ADR-0051's reservation and lasted as
  long as that reservation did. Read it for what conforming to
  `docs/convention/stack-go.md` §Service layout would have cost while
  the fields
  were closed, and for why a layout rule is still not a reason to open
  one.
- [ADR-0069](./adr/0069-the-aggregates-are-data-carriers-so-the-driver-leaves-the-domain-package.md) — the aggregates are data carriers, so the driver
  leaves the domain package. It answers the write half on evidence
  about the surface rather than about the layout: 122 one-line getters
  across the ten domain packages and no method that assigns a field.
  The store moves to `platform/internal/<domain>/postgres/`, named for
  the technology it implements against, which is what
  `docs/convention/stack-go.md` §Service layout requires.
- [ADR-0052](./adr/0052-a-concern-is-owned-by-the-boundary-whose-subject-matter-it-is.md)
  — a concern is owned by the boundary whose subject matter it is. The
  threshold above names a destination for a concern shared by two and
  leaves what owning is to the project; the ADR records which reading
  garam took, the package that made the two readings disagree, and what
  the other reading would have cost.
- [ADR-0054](./adr/0054-the-concrete-types-rule-binds-every-boundary-not-only-a-domain.md)
  — the concrete-types rule binds every boundary and not only a domain.
  Every other bullet in §Boundaries and dependency direction is stated
  over boundaries and that one was stated over domains; the ADR records
  what the tree does under both readings, why widening forbids nothing
  it does, and why what composes several boundaries stays outside the
  rule.
- [ADR-0094](./adr/0094-structural-rules-yield-only-to-what-a-framework-imposes.md)
  — this document's rules yield to a stack file only where the stack's
  framework imposes the case. The ADR records the adoption of that rule
  from the conventions template, which moves `platform-web/`: a feature
  there now reaches a sibling through its declared surface. It also
  records the adoption of the template's composition-site rule, which
  ends §Where the composition root lives' divergence from
  `docs/convention/stack-go.md`.
- [ADR-0098](./adr/0098-garam-syncs-the-convention-template-to-b29f0f1.md)
  — the composition-site rule is this document's. The ADR records the
  template sync that moved the rule out of
  `docs/convention/stack-go.md` and into
  §Where the composition root lives, which leaves that file only the
  Go path of the site.

- [ADR-0125](./adr/0125-the-repository-is-a-monorepo-of-services-laid-out-by-responsibility.md)
  — the repository is a monorepo of services laid out by
  responsibility. §Services carries its boundary rules, which sit
  above every rule in this document because they divide the
  repository before this document divides a service.
- [ADR-0132](./adr/0132-a-root-folder-is-an-executable-unit-named-service-surface-and-code-libraries-sit-under-lib.md)
  — a root folder is a service's tree, an executable unit named
  `<service>-<surface>`, or a supporting responsibility, and shared
  code libraries sit under `lib/`. It supersedes ADR-0125's table of
  folders, and §Services carries its rules.

## Open questions

- **What owns a concern once it is extracted below the boundaries.** The
  threshold above says when a concern leaves the boundary that held it.
  Nothing here says what owns it afterwards, or what admits the next one
  beside it, and no decision recorded above settles either. Until one
  does, this binds nothing.
