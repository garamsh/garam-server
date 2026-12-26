# ADR 0372: A desktop exchanges its key-bound session for a bot's token by a bot assertion its session key signed, and garam answers the record's owner as `sub`

> Status: accepted; amends ADR-0362
> Date: 2026-12-22

Drafted by the worker building the desktop side of the exchange (S5 of
the bot identity standard's plan). [ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
decision 4 says a device asks for a bot's token by presenting its
access token with an assertion about the bot, and that garam checks the
bot is the owner's, on, and put on that device. It leaves open what the
assertion is made of, which key signs it, what the exchange does with a
bot whose record names no person yet, and what is spent.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong
- Errata

## Context

- **The issuer's token endpoint already exchanges a CLI session's
  access token** for a 300-second JWT of the person alone (ADR-0141),
  and refuses an `actor_token`, `scope` or `resource`.
- **A native client's session is bound to a key** whose RFC 7638
  thumbprint the session row keeps (ADR-0370), and every refresh proves
  it.
- **`Issuer.IssueDelegation` signs a bot's token** and reads a bot's
  owner from its record (ADR-0362 decision 1), refusing an owner that
  is not the bot's.
- **A bot under no organization has no record yet.** Personal bots
  arrive with S4 of the plan; until then nothing says which person a
  bot under `root` belongs to.

## Decision

1. **The same exchange, one more parameter.** A request to the issuer's
   `/oauth/token` with `actor_token` and `actor_token_type`
   `urn:ietf:params:oauth:token-type:jwt` is a desktop's exchange for a
   bot. Its `subject_token` is the access token of a session bound to a
   key, `audience` is `policy` or `codehub`, and `scope` is required,
   one to 32 distinct action names of garam's catalogue (`grn.Actions`),
   those of `codehub` for that audience and any service's for `policy`. Without `actor_token` the exchange is what
   it was: 300 seconds, `sub` the person, and `scope` and `resource`
   refused. `resource` is refused with it too.
2. **The actor token is a bot assertion the session's key signed.** An
   ES256 compact JWS whose header has `typ` `bot-assertion+jwt`, so no
   other ES256 JWT passes as one, and carries the signing key as `jwk`,
   as a DPoP proof's does, and whose claims are `sub` (the bot's GRN),
   `aud` (the token endpoint's URL), `iat`, `exp`, `jti` and
   `cnf.jwk`, the public P-256 key the answer is bound to. `iat` is
   within 60 seconds of garam's clock and `exp` at most 60 seconds
   after it. The signing key's thumbprint is compared with the
   session's; another key's assertion is refused, and so is a session
   with none.
3. **The answer is `IssueDelegation`'s.** `sub` is the owner the bot's
   record names, which the issuer reads and no request supplies; the
   exchange passes the session's person as the owner and
   `IssueDelegation` refuses the bot unless that person owns it.
   `act.sub` is the bot, `cnf.jkt` the thumbprint of `cnf.jwk`,
   `client_id` the client the session was opened for, `sid` the
   session. It lives the shorter of 600 seconds and what the session
   has left.
4. **The assertion's `jti` is spent once, for the session's key, in the
   store DPoP proofs are spent in,** prefixed so the two never meet,
   and kept `dpop.SpentFor`, twice the assertion's window. The spend
   comes after every check that needs no write and before the token is
   signed, so a replay of one request is refused and a refused one
   writes nothing before the spend.
5. **A bot garam has no record of a person for is refused.** A bot
   under `root` is refused whatever the session, because
   `IssueDelegation` only checks that its owner is a person, and the
   person is the record's to name. A bot under an organization is the
   registered member's, active, still a member (`OwnerOf`); a bot the
   organization declared is the organization's, so no person's session
   is its owner and the exchange refuses it. A bot whose registration
   ended is refused the same way. The bot's own on/off switch and its
   placing on this device are S4's and are not read here.
6. **Every refusal is `invalid_grant`** and says no more: a session of
   no key, an assertion malformed, lapsed, early, for another audience,
   by another key or with a `cnf.jwk` that is not a public P-256 key,
   a spent `jti`, and a bot that is not the person's. A missing or
   misnamed `actor_token_type`, a `scope` that is empty, longer than 32
   names, repeats one or names no action of the audience, and a `scope` or
   `actor_token_type` without an `actor_token` are `invalid_request`.
   An issuer without the DPoP verifier refuses the exchange as a server
   fault and not as a grant.

7. **The scope is asked and not granted.** The exchange refuses a name
   garam does not know and signs the rest as asked; what the bot may do
   with the token is decided when it is used, by the policy service,
   which evaluates the owner and the bot both and allows only when both
   allow (ADR-0367). No record of the actions a bot declared exists yet,
   so the scope is not intersected with one, and this decision builds
   none.

## Rejected alternatives

- **Take the signing key from the session row alone.** The assertion
  carries `jwk` in its header, so a verifier that holds only the
  thumbprint needs the public key from somewhere; the header is where
  DPoP already puts it, and the thumbprint match is what ties it to the
  session.
- **A migration for a table of spent assertions.** The proofs' store is
  keyed by key and `jti` and swept by age, which is what an assertion
  needs, so a second table would hold the same rows.
- **Accept a bot under `root` for the session's person.** It would
  answer a token naming a person who may not own the bot, which is the
  failure the exchange exists to prevent; S4's record is what names the
  owner.
- **Check the bot's owner before and again inside `IssueDelegation`.**
  The second check is the one that signs; a first would read the
  registration twice for the same answer.

## Consequences

- A desktop cannot yet obtain a token for a personal bot; it can for a
  bot its person registered with an organization. The personal bot
  follows S4's record without a change to this exchange but decision 5's
  refusal of `root`.
- A refused request that passed the assertion's checks has spent its
  `jti`; the desktop signs a new assertion, which it does for each
  request in any case.
- The spec change is garam's `api/openapi.yaml` `/oauth/token`.

## Signs the decision was wrong

- A desktop is refused for a bot its person owns because the bot's
  registration is read at the exchange and not at the placing.
- Two devices of one person collide on an assertion's `jti`: the spend
  is by the session's key, so it would mean two devices shared a key.

## Errata

- 2026-12-26 — the decision leaves out the answer's `token_type`. It is
  `DPoP`, as RFC 9449 section 5 has it for a token bound to a key by
  `cnf.jkt`, and `Bearer` for an exchange that binds none.
