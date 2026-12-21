# ADR 0334: garam's issuer is a standard OIDC issuer whose tokens name `sub`, `org` and `aud` and whose key is replaced with two published

> Status: accepted; superseded in part by
> [ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
> (decision 2: a delegated token lives 600 seconds)
> Date: 2026-12-17

The owner's decisions of 2026-12-15 (garam is the OIDC issuer of our
services) and 2026-12-16 (an organization's cluster need not trust
garam's tokens, garamsh/garam#2998), recorded on garamsh/garam#3000.
The issue reserved 0328, which garam's own records had taken before the
repositories were split (ADR-0333), so this is garam-server's next
number. It builds on
[ADR-0141](./0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)
and the token profile of
[ADR-0138](./0138-a-caller-of-the-policy-service-presents-a-short-lived-signed-token-and-owners-write-entities-through-a-sequenced-rpc.md),
and keeps both.

## Context

- **Consumers to come trust the issuer through the standard alone.**
  The sign-in (garamsh/garam#2954), the policy service reading its keys
  by address (garamsh/garam#2956), the AuthZEN decision server
  (garamsh/garam#2948) and codehub are to verify garam's tokens with an
  ordinary OIDC library, from the discovery document, with no contract
  of garam's own.
- **One key, no way to replace it.** The issuer published the one key
  it signs with. Replacing it meant a moment when a verifier holding
  the old set met a token of the new key, or the reverse, and refused
  it.
- **The organization was only inside `sub`.** A bot's and an
  installation's GRN start with their organization, and a service read
  it by parsing the GRN. A person's GRN is under the root owner: a
  person belongs to no one organization.

## Decision

1. **The issuer identifier stays ADR-0141's**: `GARAM_IDENTITY_ISSUER`,
   `https://<host>/api`, one spelling, compared byte for byte. The
   discovery document is at `<issuer>/.well-known/openid-configuration`
   and the key set at `<issuer>/oauth/jwks`, both outside `/v1`
   (ADR-0327). The document carries every member OpenID Connect
   Discovery 1.0 requires but `authorization_endpoint`, which the
   issuer has none of until the sign-in by authorization code
   (garamsh/garam#2954) adds it with `response_types_supported`
   `code`; it now also lists `claims_supported`.
2. **Claims.** `sub` is the GRN of the person or bot the token speaks
   for; `aud` is one string, the one service it is for, and a token of
   another `aud` is refused; `org` is the organization the subject acts
   in, the first segment of its GRN, carried where the subject is under
   an organization (a bot, an installation) and absent for a person's
   token; `iss`, `iat`, `exp`, `jti`, and where they apply `sid` and
   `act`, are as before. A token lives at most 300 seconds, a delegated
   one at most an hour (ADR-0209).
3. **Two keys are published while one replaces the other.** The issuer
   signs with one key and may publish a second beside it, whose tokens
   it also accepts, until a time it is given
   (`GARAM_IDENTITY_SECOND_KEY_FILE`,
   `GARAM_IDENTITY_SECOND_KEY_UNTIL`). A replacement is three
   deployments, in this order:
   1. the new key as the second, with no end: it is published before
      it signs, so every verifier that reads the set again has it;
   2. after at least the verifiers' key cache, the new key signs and
      the old is the second, until at least an hour (the longest a
      token lives) and that cache past this deployment;
   3. after that time, the second is removed. From the time on, the old
      key is out of the set and its tokens are refused even before the
      third deployment.
   The second key is never the signing key; the time without a key is
   refused at start.

## Consequences

- An OIDC library verifies garam's tokens from the discovery document
  alone, and a key replacement refuses no live token.
- A service reads the organization from `org` rather than parsing
  `sub`; a person's token carries none, so a service that needs a
  person's organization still learns it from its own request.
- The policy service reads the set from `POLICY_JWKS_FILE`, which holds
  at most two keys; until it reads the set by address
  (garamsh/garam#2956), its file moves with each step.

## Signs the decision was wrong

- A verifier refuses a valid token during a replacement, so the cache
  time the order waits for is not the one verifiers keep.
- Services need a person's organization in the token more often than
  not, so a person's token should be bound to one organization at the
  exchange.
