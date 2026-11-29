# ADR 0200: The machine listener reads a client's address from a PROXY protocol header only from configured proxies, and labels an exchange by the subject it issued to

> Status: accepted
> Date: 2026-11-29

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Drafted for #2088, an item of the deferred inventory #2112. The number
is reserved on #2088. garam is read at
`0e8134fa92867a3718c86960a9bc81776a14f5e3`; a claim below that names no
revision holds for it.

## Context

- **Connectors in users' clusters dial the machine listener**, and
  garamsh/aurora#921 and #937 (item A-4) found three things it could
  not yet do for them.
- **The leaf names what a connector dials only if it was told to.**
  `cluster/key-material.sh` already puts `--machine-host` in the
  listener's certificate, but a deployment reached by a second name
  had no way to add one.
- **A per-address bound reads the TCP peer.** `sourceOf` in
  `platform/internal/machineapi/oauth.go` splits `r.RemoteAddr`, and
  the same address keys the registration and rotation bounds. Behind
  a balancer that rewrites the source, every connector is one
  address, so one connector's retries spend the bound of all of them
  (`deployment-contract.md` §Replicas, spreading and rollout).
- **The listener must terminate TLS itself**, under the pair a caller
  pins garam's server root against ([ADR-0040](./0040-a-pinned-garam-server-certificate-that-rotates-without-a-restart.md)),
  so nothing that terminates TLS may stand in front of it. An HTTP
  router can pass `X-Forwarded-For`; an L4 balancer that forwards the
  bytes can pass the client's address only in the PROXY protocol's
  header, which precedes the TLS bytes.
- **`garam_machine_token_exchanges_total` cannot tell one client's
  exchange from another's.** An instance's exchange and an operator's
  both count under `operator_private_key_jwt`, and `client_id` is a
  field the request carries, so a label read from it would let a
  caller mint series.

## Decision

1. **The machine listener reads a PROXY protocol header, v1 or v2,
   from a peer in `GARAM_MACHINE_TRUSTED_PROXIES` and from no other.**
   The value is a comma-separated list of addresses and CIDR ranges.
   - A connection from a listed peer must open with the header. Its
     source address becomes the connection's remote address, so the
     per-address bounds and the request log read the client.
   - A connection from any other peer must not send one, and a
     connection that does is refused: its claim of a source address
     is vouched for by nothing.
   - The header is read beneath TLS. The proxy forwards the bytes and
     this process still terminates TLS, so ADR-0040 holds.
   - Empty, the default, reads no header and the peer is the client,
     as before. An entry that is neither an address nor a range
     refuses the start, so a typo does not leave a proxy untrusted
     unseen.
2. **No forwarded HTTP header is read.** The listener is reached by
   TCP passthrough, and a header a client writes is a claim its own
   connection cannot verify.
3. **`garam_machine_token_exchanges_total` carries `client_id`**, the
   subject the handler resolved and reported for the token it
   issued, in its string form, and empty where no token was issued.
   No value the caller sent becomes a label, so the series are
   bounded by the operators and instances garam holds.
4. **The leaf carries every name a connector dials.** The names are
   the script's, and the chart renders no certificate:
   `cluster/key-material.sh` takes `--machine-host` and a repeatable
   `--public-name`, each added to the certificate's subject
   alternative names beside the Service's own.
5. **The chart carries the trust as `machine.trustedProxies`**, a
   list that renders `GARAM_MACHINE_TRUSTED_PROXIES` and renders
   nothing when empty.

## Consequences

- A cluster whose balancer rewrites the source turns on that
  balancer's PROXY protocol and lists its addresses; each connector
  then spends its own registration bound.
- A listed proxy's own health check, a bare TCP connect with no
  header, is refused on this port. The probe listener on
  `GARAM_MACHINE_HEALTH_ADDR` serves probes.
- A series per client exists on the exchange counter. An instance's
  exchange now reads apart from an operator's by its `client_id`,
  which closes the open question in `clusters.md`.
- Moving a proxy's address list is a deployment change, a rollout of
  the machine workload.

## Signs the decision was wrong

- The cardinality of `client_id` outgrows the metrics store, which
  would move the identity into the request log and out of the label.
- A deployment's balancer cannot speak the PROXY protocol, so it
  cannot have a per-client bound and the choice is between a header
  and a shared bound.

## Rejected alternatives

- **Reading `X-Forwarded-For` from a trusted proxy.** The only proxy
  garam admits forwards bytes, and an HTTP router that could add the
  header terminates TLS, which ADR-0040 refuses.
- **Reading `client_id` from the request for the label.** It is
  unverified, and a caller could create a series per request.
- **A chart-rendered Certificate for the public name.** The chart
  creates no Secret and holds no key material; the pair is
  produced and renewed where the server root's key is kept.
