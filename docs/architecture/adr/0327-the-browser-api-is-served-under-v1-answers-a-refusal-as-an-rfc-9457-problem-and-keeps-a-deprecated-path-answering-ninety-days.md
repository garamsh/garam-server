# ADR 0327: The browser API is served under /v1, answers a refusal as an RFC 9457 problem, and keeps a deprecated path answering ninety days

> Status: accepted
> Date: 2026-12-16

Drafted for #2951. The decision is sauce's in #2465 §3 (2026-12-15),
with the lead's decisions recorded on #2951. For
`platform/api/openapi.yaml` it supersedes
[ADR-0049](./0049-neither-published-specification-promises-anything-across-versions.md);
ADR-0049 stands for `platform/api/machine.yaml`.

## Contents
- Context
- Decision
- What this does not decide
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

garam has published no release, and the first one fixes what the
desktop app, the CLI and the web apps call. Until now the browser API
promised nothing across versions (ADR-0049): its paths had no version,
its `version` field moved with nothing, and no path could be retired
with notice because the contract had no notion of one.

A refusal was `{kind, message}` under `application/json`. `kind`
(and, where one applies, `reason`, `path` and `resource`) is what a
client branches on, and `message` is English for a person. RFC 9457
names the same split — a problem type and status for a program, a
`detail` for a person — and a generic HTTP client or proxy reads
`application/problem+json` without knowing garam.

## Decision

1. **Every path of `platform/api/openapi.yaml` is under `/v1`**, except
   the issuer's `/.well-known/openid-configuration`, `/oauth/jwks` and
   `/oauth/token`, which stay where OpenID Connect discovery puts them.
   `/healthz`, `/readyz` and `/metrics` carry no prefix, and the machine
   listener and the cluster-connection routes are not this contract.
   `/v1` is the contract's major version: a change that breaks a caller
   of a `/v1` path is not made under `/v1`. The paths moved at once,
   with no alias or redirect for the unversioned ones, because nothing
   released calls them. The sign-in callback a provider redirects to is
   `/v1/auth/callback/{provider}`.
2. **A refusal is an RFC 9457 problem** served as
   `application/problem+json`. `type` is `about:blank` — the status is
   the problem, and garam mints no URL for a page that does not exist —
   `title` the status's reason phrase, `status` the status code,
   `detail` what `message` was, and `instance` the request's path.
   `kind`, `reason`, `path` and `resource` are extension members with
   their meaning unchanged, and `message` is gone. The schema keeps the
   name `Error`. A client shows `detail` and branches on `kind` and
   `reason`, never on `detail`.
3. **A path garam means to remove is deprecated first, and keeps
   answering at least ninety days.** From the change that marks its
   operation `deprecated: true`, each answer carries
   `Deprecation: @<unix seconds>` (RFC 9745), when it was deprecated,
   and `Sunset: <HTTP-date>` (RFC 8594), when it stops answering, at
   least ninety days later. The browser listener's table of deprecated
   routes is keyed by the route pattern its router matched, and a test
   holds every entry to the ninety days. The table ships empty.

## What this does not decide

- How the machine listener and the cluster-connection interface are
  versioned. ADR-0049 and ADR-0079 stand for those.
- What a `/v2` would be served beside: whether `/v1` is kept, and for
  how long, is decided when there is a `/v2`.

## Rejected alternatives

- **Keep the unversioned paths as aliases.** Nothing released calls
  them, so an alias would carry a second path for no caller and would
  itself need a deprecation.
- **A version in a header or the media type.** A path prefix is what
  the web apps' `/api/*` rewrite, a proxy's route and a log line all see
  without parsing a header.
- **A `type` URL per refusal.** `kind` and `reason` already name the
  refusal; a URL that opens nothing would be a promise no page keeps.
- **Keep `message` beside `detail`.** Two fields with one value invite
  a client to read the one that is later dropped.

## Consequences

- The Go SDK, the TypeScript SDK and the CLI's commands are generated
  from the specification and call `/v1`. The TypeScript client puts
  `/v1` on the route a caller passes, in `garamRequest` alone; the web
  apps' `/api/*` rewrite passes a path on unchanged, so a browser calls
  `/api/v1/…`.
- A deployment's provider redirect URLs end in
  `/v1/auth/callback/{provider}`.

## Signs the decision was wrong

- A route is removed under `/v1` without having been in the table for
  ninety days, or a client is found branching on `detail`.
