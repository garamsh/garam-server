# ADR 0377: The registered bot's credential, the opaque bot token and the unbound service token are removed, and the delegated token is a bot's one credential

> Status: accepted; supersedes in part ADR-0189 (the exchange for an
> opaque token), ADR-0191 (the opaque token it bound), ADR-0192
> decision 10 (a withdrawal of bot hosting revokes bot tokens),
> ADR-0255 (the registered bot's credential), ADR-0275 (a bot places an
> order as itself) and ADR-0374 decision 1 (beside the old credential)
> Date: 2026-12-22

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Drafted by the worker building S8 of the bot identity standard's plan.
[ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
decided that these go; this records their removal and what it changes.

## Context

- Since [ADR-0374](./0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)
  every route a bot calls takes the delegated token, so three other
  credentials name a bot: `garam_rbt_`, `garam_bt_` and the unbound
  service JWT of
  [ADR-0209](./0209-a-bots-token-for-an-apps-deployment-is-an-unbound-jwt-of-garams-issuer.md).
  None of them names the owner, so the policy service is asked about
  the bot alone.
- The callers move in the garam repository: its connector and runtime
  (garam#3275) and its desktop (garam#3276). Releases installed before
  those still use the old credentials.

## Decision

1. **The delegated token beside a proof of its key is a bot's one
   credential.** The issuing, rotation and revocation of the registered
   bot's credential, the exchange for a `garam_bt_` token, the exchange
   of that token for a service token, and every branch that read either
   old bearer are removed. A route answers an old one as it answers any
   unknown credential, `401`; introspection answers it
   `active: false`; the token endpoint answers the two removed subject
   forms `invalid_request`.
2. **Migration `000191` deletes the rows and keeps the tables.** A
   server of the release before reads `registered_bot_credentials` and
   `bot_tokens` while it runs beside the new one, so dropping them would
   fail its requests
   ([ADR-0178](./0178-a-migration-is-compatible-with-the-release-before-it.md)).
   With the rows gone no old credential resolves on either server. A
   migration of the release after drops the tables and redefines the
   trigger that deletes from `bot_tokens`. The down migration restores
   no row: a credential's plaintext was never kept, and its hash is
   gone.
3. **A withdrawal of bot hosting deletes the grant alone.** There is no
   stored token to revoke. The exchange refuses the installation from
   then on, and a token already signed lapses within its ten minutes.
4. **This is released after the callers are.** It is merged once a
   desktop and a connector that use only the delegated token are
   released, since a bot on an older one stops.

## Rejected alternatives

- **Drop the tables now.** The server of the release before would fail
  on every request that carries an old credential, and on a
  declaration's tombstone and a key's revocation, which delete from
  `bot_tokens`.
- **Keep the old branches until the tokens expire.** A registered bot's
  credential does not expire.
- **Keep a list of signed delegated tokens to revoke.** A token lasts
  ten minutes, and garam's own routes read the three switches on every
  request (ADR-0374).

## Consequences

- A bot on a desktop or connector released before stops at this
  release.
- A tombstoned declaration and a revoked connector key stop the next
  exchange and no longer cut a delegated token already signed, which
  lapses within ten minutes; the switch, the owner and the device's
  hold are still read on garam's own routes.
- No bot places an order or reads one. A delegated token never reached
  the three order routes, since no action names an order a bot places as
  itself (ADR-0374 decision 2), so the removed credential was the only
  way in
  ([ADR-0275](./0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)).
  A person still orders for a bot of theirs. A bot that is to order
  again needs an action for it, which is a decision of its own.
- A withdrawal of bot hosting is likewise felt within ten minutes.
- An installed app that verifies the unbound service token offline is
  handed none. codehub's ADR 0102 records that it refuses a token
  without `cnf`.
- The credential events and audit records of the removed credentials
  stay.

## Signs the decision was wrong

- A caller nobody named asks the removed exchange and is refused in the
  token endpoint's log.
- A bot must be cut off sooner than ten minutes and no switch does it.
