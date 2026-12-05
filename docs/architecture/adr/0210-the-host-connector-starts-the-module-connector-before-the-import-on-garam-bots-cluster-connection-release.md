# ADR 0210: the host connector starts the module connector/ before the import, on garam-bot's cluster-connection release

> Status: accepted
> Date: 2026-12-05

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Task G1 of the local-bot goal, garam#2207. garam is read at
`2cb1a8d8`, and garam-bot's `api` module at `v0.16.0`.

## Context

ADR-0196 decision 6 orders the work: garam#2133 copies the cluster
connector and interface 4 into garam, after garam-bot's split
(garam-bot#1368), and `connector/cmd/host` follows it (garam#2134). Its
decision 1 has the connector require interface 4 as
`lib/cluster-connection`.

The local-bot goal needs a PC to register with garam before either has
happened. What `cmd/host` needs of interface 4 is registration, the
token exchange and key rotation. The platform serves those today, and
garam-bot's `api` module holds their specification and a reference
server at `cluster-connection/v1alpha1/`.

## Decision

1. **`connector/` starts now, with `cmd/host` alone.** It does not wait
   for garam#2133, garam-bot#1368 or garam#2084.
2. **It takes interface 4 from garam-bot's `api` module at its released
   tag** until `lib/cluster-connection` exists. The module publishes no
   client of these calls, so the connector holds its own, copied in
   behaviour from garam-bot's `operator/internal/clusteridentity` and
   `operator/internal/machinetoken`, and tests it against the module's
   reference server.
3. **The copy differs where a host differs from a cluster.** A host's
   registration tokens arrive from the daemon one at a time (interface
   12 REG-1), so each registration generates a new key and replaces the
   identity held only once garam answers it. The key and record are a
   file only the connector's account reads, not a Secret.
4. **This supersedes ADR-0196 in part:** decision 6's order for
   garam#2134, and decision 1's requirements of
   `lib/cluster-connection` for as long as it is not built and of
   `lib/grn`, which the connector does not require: it keeps the GRN
   garam answers as text. The rest of ADR-0196 stands.

## Consequences

- garam#2133 imports into a `connector/` that exists. It adds
  `cmd/cluster`, moves interface 4 to `lib/cluster-connection`, and
  decides which of the two clients of registration, exchange and
  rotation both binaries keep.
- Until then the logic exists twice, here and in garam-bot, and a fix
  to one is carried to the other by hand.
- The connector has no release until it is packaged.

## Signs the decision was wrong

- A fix to garam-bot's cluster connector identity misses the host
  connector and shows up as a defect there.
- garam#2133 cannot give both binaries one client without rewriting
  `connector/internal/identity`.
