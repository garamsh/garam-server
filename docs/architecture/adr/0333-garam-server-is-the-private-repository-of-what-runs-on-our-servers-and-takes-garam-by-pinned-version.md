# ADR 0333: garam-server is the private repository of what runs on our servers and takes garam by pinned version

> Status: accepted
> Date: 2026-12-17

The owner's decision of 2026-12-16 (sauce), recorded on
garamsh/garam#3013, which moves the server side of garam into this
repository with its history. It is garam-server's first decision of its
own: the records numbered below it were carried over with that history
and keep garam's numbering. garam's 0331 and 0332 were written on garam
after the history was taken and are garam's records, so this one is
0333; garam-server numbers on from here and garam goes on with its own
sequence. It replaces the repository
boundary of
[ADR-0125](./0125-the-repository-is-a-monorepo-of-services-laid-out-by-responsibility.md)
(one monorepo of every service, joined by `go.work` and pnpm
workspaces) and of
[ADR-0218](./0218-garam-absorbs-garam-bot-under-bot-and-the-daemon-boundary-becomes-a-module-boundary.md)
(garam's server and `bot/` in one tree, kept apart by a check), and
keeps the rest of both records.

## Context

- **Two audiences, one tree.** garam was one repository holding what
  runs on a person's computer and in their own cluster (the desktop
  app, the CLI, `bot/`, the connectors) and what runs only on our
  servers (the platform, the console, the site, the policy service and
  their deployment). The first is to be public; the second is not.
- **The server already reached the rest through contracts.** The
  platform imports garam's `bot/api`, `lib/errorx` and `lib/grn`, serves
  the cluster-connection interface from `bot/api`'s specification
  (ADR-0196), and the two web apps import `@garam/design` and
  `@garam/platform-sdk-ts`. Its suites build garam-cli's `garam`. In one
  tree each of these was a `replace` to a folder, a `workspace:`
  dependency or a `../` path.
- **Nothing outside garam-server imports it.** No module of garam
  requires the platform or `lib/policy-sdk-go`; garam reaches the
  server only over its published API.

## Decision

1. **Two repositories.** garam (public) keeps what runs on a user's
   computer and in a user's cluster: `garam-desktop/`, `garam-cli/`,
   `bot/` with the operator, `connector/`, `lib/design`, `lib/errorx`,
   `lib/grn`, `lib/platform-sdk-go`, `lib/platform-sdk-ts`, `lib/session`,
   the API specifications (moving to garam's `api/` in garam#3014),
   `packaging/` and the `bot-*`/`operator-*` workflows. garam-server
   (private) holds what runs only on our servers: `platform/`,
   `platform-web/`, `site-web/`, `policy/`, `deploy/` and
   `lib/policy-sdk-go`, with the server code generated from the
   specifications, the images and chart releases, and the server's
   records and documents. Folder names are kept as they were in garam.
2. **Dependencies point from garam-server to garam, never back.**
   garam imports nothing of garam-server, by module, package, path or
   file. garam-server's modules are `github.com/garamsh/garam-server/...`;
   garam's keep their paths.
3. **garam-server takes garam by one pinned version.** Every go.mod
   here that needs a garam module requires it by version (`bot/api`,
   `lib/errorx`, `lib/grn`, and `garam-cli` as a tool of the platform's
   suites), with no `replace` into a garam folder; the web apps take
   `@garam/design` and `@garam/platform-sdk-ts` as pnpm git
   dependencies naming a ref and a `path:`, never from a registry and
   never by `workspace:`. All of them name the same garam commit, so
   the server is built against one version of garam. A version is a
   module tag on garam (`lib/grn/v0.1.0-dev.1`, `bot/api/vX.Y.Z`, ...)
   once one is pushed; until then it is that commit's pseudo-version,
   which names the same tree.
4. **A specification garam owns is read at the pinned version.**
   Generation and the tests that read a specification or a generated
   file garam commits read it from the pinned module in the module
   cache, never from a copy: the cluster-connection server generates
   from `bot/api`'s specification, and `make -C policy check-gen`
   compares what the manifests generate with the GRN catalogue of the
   pinned `lib/grn`. Each module's `check-gen` stays in its `make ci`.
5. **A change to a specification goes garam first.** The order is: a
   pull request on garam changing the specification (and what garam
   generates from it), merged and tagged; then a pull request here that
   moves the pin to that version and lands the server side, with
   `make gen`'s output. A change to the policy manifests that moves the
   GRN catalogue lands the catalogue in garam's `lib/grn` the same way,
   generated with `make -C policy gen CATALOGUE=<garam>/lib/grn/catalogue_gen.go`.
6. **garam-server is checked alone.** `make ci` from a fresh clone needs
   no checkout of garam; `.github/workflows/ci.yml` runs each affected
   module's `make ci` and suites. The bot boundary check, the desktop
   and bundle packaging and the `bot-*`/`operator-*` workflows stay in
   garam.

## Consequences

- garam can be published without the server, and the server's
  internals stay private.
- A change that crosses the line takes two pull requests and a tag, in
  that order; one that does not cross it stays in one repository.
- The server's build fetches garam from GitHub through the Go module
  proxy and pnpm, so garam's history must keep every pinned commit
  reachable: a pinned commit is never rewritten.
- The pinned garam may be older than garam's `dev`. A breaking change
  on garam reaches the server only when a pull request here moves the
  pin, and that pull request's CI is where it breaks.
- `tooling/ci/modules` lists garam-server's modules alone; a garam
  module is no row of it, and its version reaches a module through the
  go.mod or package.json that pins it.

## Signs the decision was wrong

- Most server changes need a garam pull request first, so the order of
  decision 5 is a queue rather than a rare step.
- The pins of decision 3 drift apart because one is moved without the
  others, and the server is built against two versions of garam.
- garam needs something of garam-server (a type, a test fixture, a
  generated file) and the one-way dependency is bent to give it.
