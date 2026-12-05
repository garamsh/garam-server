# ADR 0214: The token endpoint is also accepted, and answered, under the machine issuer

> Status: accepted
> Date: 2026-12-06

Supersedes part of
[ADR-0102](./0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md):
in its `aud` rule, that the configured token endpoint URL is the one
accepted value, with no alias and no origin-only substitute. Closes
garam#2226, for the local-bot goal garam#2207.

## Context

A connector on a person's PC registers at the machine listener's
public name, `GARAM_MACHINE_ISSUER`, and was answered
`GARAM_MACHINE_TOKEN_URL`, which on aurora is the in-cluster Service
name. It could not reach it. Changing that value re-keys every keyed
Operator and breaks every control service whose assertion names it, so
it stays. The listener holds both names already, and RFC 7523 §3 lets
`aud` be the authorization server's token endpoint URL or its issuer.
A second configured URL was rejected: it adds a value a deployment can
set to disagree with the issuer it already names.

## Decision

1. An assertion presented at `/oauth/token` names as `aud` one string
   of this set, compared byte for byte: the configured token URL,
   `<GARAM_MACHINE_ISSUER>/oauth/token`, or `GARAM_MACHINE_ISSUER`.
   This holds for an Operator's, a connected cluster's, an
   installation's and an app key's assertion, and for the bot token
   exchange's `audience`. An installation's assertion also keeps naming
   `GARAM_IDENTITY_ISSUER`; its naming the token URL at the exchange
   admits again the form #1820 withdrew there. Introspection takes none
   of the three.
2. A DPoP proof's `htu` names the configured URL or the issuer's, each
   compared as RFC 9449 compares it.
3. A key rotation's two JWSs name as `aud` the rotation route beside
   the configured token URL, or under the issuer.
4. A registration answers `tokenUrl` as the issuer's token endpoint
   where the issuer's host, port included, differs from the configured
   URL's, and as the configured URL otherwise. Operator key issuance
   keeps answering the configured URL.
5. With no token URL configured, no exchange is served, as before.

## Consequences

- Nothing is re-keyed, and a holder of the configured URL keeps working.
- The public name must route to the machine listener with its TLS
  intact, and its certificate must carry that name.
- Every connector that registers where the two hosts differ is answered
  the public name, one inside the cluster included, so it must reach it.
- A cluster registered before this keeps the URL it was answered until
  it registers again.
- An assertion naming the issuer is good at this listener whichever
  route it was meant for under the same `typ`; its `jti` is still spent
  once.

## Signs the decision was wrong

- A connector inside a cluster fails to exchange because it cannot
  reach the public name.
- A deployment needs a third name for the same listener.
