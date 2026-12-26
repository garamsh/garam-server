# ADR 0426: A sign-in start is bounded by address, and the Go processes answer metrics on a port of their own

> Status: accepted
> Date: 2026-12-26

## Context

Starting a sign-in takes no credential and writes a row. The provider
redirect and the device code are each bounded for the deployment as a
whole
([ADR-0030](./0030-the-login-write-rate-is-bounded-at-the-store.md),
[ADR-0120](./0120-a-person-signs-the-cli-in-by-the-device-grant-and-holds-a-server-side-session-as-a-bearer.md)),
so one client could hold every slot. The other writes anybody may make
are also bounded by client. `serve api` answered `/metrics` and its
probes on the port requests come to, which the web applications forward
to.

## Decision

**`GET` and `POST /v1/auth/login/{provider}`, and `POST
/v1/auth/device`, are each bounded by client**: 30 in ten minutes from
an IPv4 address or an IPv6 /64, and 150 from an IPv6 /48, in a budget of
each one's own. The client is what
[ADR-0415](./0415-a-password-is-tried-a-few-times-for-one-username-from-one-client-and-no-client-keeps-another-out.md)
reads from the trusted proxies. The bound is asked before the
deployment's, which stands as it was. It is counted in the process, so
behind N replicas it is N times as wide. A refused device code answers
429 with `Retry-After`; a refused login, which a browser opened,
redirects to the sign-in page saying so. The poll of
`/v1/auth/device/token` is not a start and is not bounded so.

**`serve api` and `serve machine` answer `/metrics` on a second port
alone** (`GARAM_METRICS_ADDR`, default `:9090`), and the port requests
come to answers 404 there. `serve api`'s `/healthz` and `/readyz` move
with it. `serve machine`'s probes stay on its probe port. This
supersedes, in part,
[ADR-0021](./0021-liveness-and-readiness.md): the port `serve api`'s
probes answer on.

## Consequences

Where the web applications' address is not listed in
`GARAM_API_TRUSTED_PROXIES`, everybody who comes through them is one
client and shares these bounds. A deployment that writes its own
manifests moves `serve api`'s probes to the metrics port. Running both
processes on one host takes a `GARAM_METRICS_ADDR` for one of them.

## Rejected alternatives

- **Refusing the three paths in the web applications' proxies.** It
  leaves them on the listener for anything that reaches it, and a proxy
  has to know every spelling of a path.
- **Counting in the database.** The deployment's bound is already there,
  and a bound that a replica multiplies still keeps one client from all
  of it.
