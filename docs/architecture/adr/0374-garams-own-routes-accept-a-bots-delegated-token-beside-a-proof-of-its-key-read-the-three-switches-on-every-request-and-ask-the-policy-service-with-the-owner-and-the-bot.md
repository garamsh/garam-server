# ADR 0374: garam's own routes accept a bot's delegated token beside a proof of its key, read the three switches on every request, and ask the policy service with the owner and the bot

> Status: accepted; amends ADR-0372 decision 1 and ADR-0368 (garam's own
> routes read the switch);
> added to by
> [ADR-0395](./0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
> (a personal bot's token names an errand, which is read on each
> request); superseded in part by ADR-0501
> Date: 2026-12-22

Drafted by the worker building S7 of the bot identity standard's plan.
[ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
decision 9 says garam's own routes read the three switches on every
request, and [ADR-0368](./0368-a-persons-bot-is-a-record-under-root-whose-identifier-garam-draws-one-bot-is-switched-off-by-who-may-register-it-and-the-exchange-refuses-a-bot-switched-off.md)
records that they read none yet. This is the decision that makes them
read them: which routes take the delegated token, what is checked, what
is recorded, and what the policy service is asked.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong
- Errata

## Context

- **A token the issuer signs is only as good as the routes that read
  it.** `signer.Key.VerifyBound` checks a signature, the dates and that
  the proof's key is the one `cnf.jkt` names; it reads no switch.
- **The routes a bot calls take two credentials already:** a registered
  bot's `garam_rbt_` bearer on the browser-facing listener, and an
  opaque `garam_bt_` token on the machine listener's mailbox. Deleting
  them is S8, not this decision.
- **The policy service evaluates the owner and the bot both** where a
  question carries an actor (ADR-0367, ADR-0368), and
  `iam:message.send`, `iam:bot.tool-call`, `iam:bot.site-reach` and
  `iam:bot.secret-use` apply to bots alone, so an owner as subject is
  `PRINCIPAL_NOT_APPLICABLE` and the double evaluation never allows.
- **An app says what it does with the actor** (garam ADR-0362
  decision 6): level 0 reads neither `act` nor `cnf`, level 1 reads
  `act`, level 2 also checks `cnf` and asks the policy service with the
  actor.

## Decision

1. **Garam's own routes take the delegated token beside the old
   credential.** A request under the `DPoP` scheme with a token that is
   not a `garam_bt_` one is read as the bot's delegated token, and the
   `DPoP` header is its proof. This is so on the machine listener's bot
   mailbox, its message post and the cluster's connection token, and on
   the browser-facing listener wherever a route reads `actor`
   (`api.Server.actor`) or `botCall`: the Cowork routes a bot calls, the
   registered bot's mail and its connection token. `Bearer garam_rbt_…`
   and `garam_bt_…` are read as before. The token's `aud` is the issuer's
   own identifier, which is reserved already and so no app's audience:
   the desktop exchange (ADR-0372 decision 1) accepts it as an
   `audience` when an `actor_token` is present, beside `policy` and
   `codehub`. A post under the delegated token holds no execution fence.
2. **What is checked, in order.** The proof is read and checked against
   the request's method, its URL as garam serves it (the issuer's origin
   and the request path) and the token's hash, without spending it. The
   token is verified with `VerifyBound` against the proof's key, is
   garam's own for `aud` the issuer's identifier, names a user or an
   organization as `sub` and a bot as `act.sub`. Then the **three
   switches are read on this request**: the bot's owner is read again
   and must be `sub` (which fails an owner suspended or gone, a
   registration ended, a bot switched off, and a bot whose owner
   changed); the session `sid` names must exist and be `sub`'s, and a
   token with no `sid` is a cluster's, whose `client_id` instance must
   still be held. The proof's `jti` is spent last, so a request refused
   for any other reason spends none. Every refusal is the same
   `unauthenticated` with the DPoP challenge and names no cause.
3. **A refusal is a credential event; an acceptance is not.** A token
   refused after the bot and owner were read is recorded in
   `audit_credential_events` as the bot's `bot_delegation` credential
   with action `use`, refused, the error's kind, and the owner, the
   device and the audience beside it. A request accepted writes no
   credential row, since a bot calls these routes without bound. The
   send event of a message the bot posts carries the owner in a new
   `owner_grn` column, so the audit names who the bot acted for beside
   who acted. Migration `000180` widens the action check and adds the
   column.
4. **The question names the owner as subject and the bot as actor.**
   Wherever a route's caller is a bot acting by the token, the policy
   question is `Subject` the owner and `Actor` the bot: in
   `machineapi/send.go`, `api/org.go`'s `asks` for every route that
   asks as the caller, and `api/cowork_bot_read.go`'s read check. A
   person or a bot with its own credential is asked as itself with no
   actor. **`iam:message.send`, `iam:bot.tool-call`, `iam:bot.site-reach`
   and `iam:bot.secret-use` apply to a `User` too**, and the roles that
   hold them are `role-owner`, `role-admin` and `role-member` beside
   `role-worker`, so the owner side of the double evaluation can allow
   and an organization's forbid on the owner is the owner side's denial.
   The documents' actions are not touched: they are another change's.
   **A person with no actor is allowed none of the four.** The policy
   service sets `context.acted` on every question for these actions,
   true where the question names an actor and false otherwise, whatever
   the caller sent, and the system policy `user-acts-through-a-bot`
   forbids a `User` principal unless `context.acted` is true. A plain
   user asking `iam:message.send` as themselves is refused as before.
5. **The connection token's answer names how it is presented and who
   asks.** It carries `kind`, `Bearer`, which is what every provider
   token garam hands a gateway is, and `user_agent_comment`,
   `garam-bot=<bot GRN>; owner=<owner GRN>`, the owner left out where
   garam has none to name (a request under the old credential). Both are
   GRNs, which carry no name or address. The specification names them in
   its own change.
6. **A token whose owner is an organization is signed only for a level-2
   deployment.** The level is a member of `GARAM_APP_DEPLOYMENTS`'
   entry, `level` 0, 1 or 2 and 0 where unstated; a value outside them
   is an invalid configuration. `bot.MintDelegation` refuses an
   organization's token to a deployment below 2 as permission denied
   before anything is spent. Garam's own routes are level 2.
7. **Introspection answers the actor only beside a matching proof.**
   `/oauth/introspect` takes an optional `dpop_jkt`, the thumbprint of
   the key of the proof the calling installation verified with the
   token; the installation has authenticated by `private_key_jwt`, and
   garam holds no request of the bot's to check a proof against. Where
   it is given, the token is active only if it is bound to that key and
   the three switches hold, and the answer carries `act`, `client_id`
   and `scope`; a mismatch, or a token that is not a bot's, is
   `active: false`. An empty `dpop_jkt` is `invalid_request`. Without
   it a bound token is inactive, as before.
8. **A token is held to the action of the route, to its own bot and to
   its organization.** Each route refuses a delegated token whose
   `scope` lacks the action the route needs with `insufficient_scope`
   (`403`, and `WWW-Authenticate: DPoP error="insufficient_scope"` on
   the machine listener), and records it as a refused use:

   | Route | Action |
   | --- | --- |
   | bot mailbox poll and ack, message post, chat, room, presence, access record, the registered bot's mail | `iam:message.send` |
   | Cowork read check, shared page list and get | `iam:document.read` |
   | shared page change and comment, todo run | `iam:document.write` |
   | connection token, browser and machine listener | `iam:bot.secret-use` |

   No action names a connection, so the connection token takes
   `iam:bot.secret-use`, the action for a bot using a secret. A mailbox
   is the token's own bot's: a poll or ack naming another recipient is
   refused. The Cowork read check's `bot` must be the token's bot,
   refused the same whether that other bot exists or not. On the
   browser-facing listener the bot's organization must be the route's
   organization.

## Rejected alternatives

- **An audience for each of garam's routes.** The issuer's identifier
  names garam, which is the whole of these routes, and is reserved.
- **A table of an app's level.** The deployment's entry already holds
  what an app is; a column would carry the same value twice.
- **Record every accepted request.** A bot polls and posts without
  bound; the send event and the change events record what it did, and
  the credential events what was refused.
- **Open the four actions to every principal.** Only the roles of an
  organization's people and the worker role hold them, so no one
  outside the organization is allowed anything new.
- **Read the switches once at the exchange.** That is the exchange's
  own check (ADR-0362 decision 9); the point of reading them again is
  that the token lives for ten minutes.

## Consequences

- A bot's old credentials still work; S8 removes them.
- An organization whose role set has been narrowed by a forbid on the
  owner now stops the owner's bots too, which is what the double
  evaluation is for.
- The specification's `kind`, `user_agent_comment` and introspection
  `act`, `client_id` and `scope` fields are generated from the garam
  repository's change; the cluster-connection specification under
  `bot/` still names the machine answer without them, so its handler
  writes them beside the generated shape.
- A deployment that declares no level gets no organization-owned token.

## Signs the decision was wrong

- A route that reads `actor` is called by a bot whose switch was thrown
  and answers.
- An owner is denied a bot's `iam:message.send` by a role no
  organization chose, because the four actions reach `role-member`.
- The credential events for a refused `use` grow faster than they are
  read.

## Errata

- 2026-12-22 — §Decision 2 reads the device switch as the session or the
  instance still being held. That bounds a request by the token's 600
  seconds, and a request held open past them had no such bound: a
  stream went on after the device's key was withdrawn. A stream now
  reads that key beside the three switches at each keep-alive
  ([ADR-0373](./0373-a-page-is-an-iam-document-the-platform-feeds-and-its-shares-listed-only-home-and-default-role-are-policies-the-platform-writes-and-every-page-route-asks-on-the-page.md) decision 9). The decision stands for every other
  request.
  A token issued within five seconds after the withdrawal is refused a
  stream too, 401 at its opening, so its caller asks for a new one once
  they are past. A key whose rotation's rollover ended counts as
  withdrawn.
- 2027-01-01 — §Decision 4 asks a bot with its own credential as itself
  with no actor. On a Cowork route a personal bot with its own
  credential is now asked about with its owner as subject and itself as
  actor, as
  [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
  has the owner asked with their bot: a page its owner may not open, the
  bot does not open either. A bot its organization owns, and every
  route outside Cowork, are asked as before.
