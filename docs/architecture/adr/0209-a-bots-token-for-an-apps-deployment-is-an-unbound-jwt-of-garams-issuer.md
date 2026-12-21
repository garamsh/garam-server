# ADR 0209: A bot's token for an app's deployment is an unbound JWT

> Status: superseded by
> [ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
> Date: 2026-12-05

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Drafted for #2189.

## Context

- garam-bot's ADR 0054 has a bot's workspace reach codehub with a
  short-lived token of codehub's audience, which the bot's process
  obtains from garam and hands to the workspace.
- ADR-0191 binds every token garam issues to a bot's process to that
  process's key. The harness in the workspace does not hold the key and
  cannot sign DPoP proofs, and codehub verifies bearer JWTs.
- ADR-0141 caps an issued JWT at 300 seconds and takes its audiences
  from a static list. A deployment's audience is configuration
  (ADR-0207), and ADR 0054 has the process rewrite the token every 40
  minutes.
- Alternatives. A token bound to the workspace's own key needs a proof
  signer in every harness and DPoP verification in codehub. An opaque
  token codehub introspects at each call is a bearer token too, and
  adds a call to garam to every request. A proxy in the process that
  signs for the workspace puts git traffic through the bot's process.

## Decision

1. **The bot's process exchanges its bot token for a JWT** at the
   machine listener's token endpoint (RFC 8693): `subject_token` the
   bot token, `subject_token_type` the access token type,
   `requested_token_type`
   `urn:ietf:params:oauth:token-type:jwt` and `audience` a
   deployment's audience. The request carries one DPoP proof by the key
   the bot token is bound to, with its `ath`, under ADR-0191 decisions
   3 to 5. There is no actor token.
2. **garam answers only where the declaration asks for the app.** The
   audience names a deployment registered in the bot's organization
   (ADR-0207), and the bot's live `Bot` declaration names, in
   `permissions.services`, an entry whose name is that app and whose
   audience is that audience. Anything else is `invalid_target`. No
   path branches on codehub.
3. **The JWT is garam's OIDC issuer's.** `sub` is the bot's GRN, `aud`
   the audience asked, `act.sub` the place's GRN, with `iss`, `iat`,
   `exp` and `jti`. It carries no `cnf` and no `sid`. It lives at most
   an hour and no longer than the bot token exchanged.
4. **It is not bound to a key.** This supersedes ADR-0191 decision 1 in
   part, for this token alone: whoever holds it can use it. Every other
   token garam issues to a bot's process stays a DPoP token.
5. **It supersedes ADR-0141 in part**, for this token alone: decision
   3's 300 seconds, decision 5's static list of audiences, and decision
   6 in that the token carries `act` and no `sid`. The signer keeps
   300 seconds for every other token it signs.

## Consequences

- codehub verifies the token as it verifies others, offline against the
  JWKS, and reads the bot from `sub` and the place from `act.sub`.
- A copy of the token works from anywhere until `exp`. Tombstoning the
  declaration, withdrawing the key or removing the installation stops
  the next exchange and does not recall a token already issued, which
  survives up to an hour.
- garam's introspection answers such a token inactive, since it names
  no session, so a verifier cannot ask whether it was withdrawn.
- The exchange asks the policy service nothing: whether the instance's
  installation still hosts bots was decided when the bot token was
  issued, and withdrawal removes bot tokens.
- A bot exchanges at most 30 a minute. No row records an issued JWT;
  the listener's issuance evidence does.

## Signs the decision was wrong

- A leaked token is used from outside the workspace.
- An operation has to be refused within seconds of a bot's withdrawal.
- A harness or a client of codehub can sign DPoP proofs, so the token
  could be bound after all.
