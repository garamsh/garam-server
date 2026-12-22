# ADR 0255: A registered bot reads and answers its mail with a credential of its own, and the organization reads who opened it

> Status: accepted; superseded in part by
> [ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
> (a registered bot's credential goes)
> ; superseded in part by
> [ADR-0377](./0377-the-registered-bot-credential-the-opaque-bot-token-and-the-unbound-service-token-are-removed-and-the-delegated-token-is-a-bots-one-credential.md)
> (the credential and its rotation are removed)
> Date: 2026-12-13

Built for #2775. Completes decisions 9 and 12 of
[ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md),
which left the bot's credential, the routes that read and answer as it,
and the table and route of the access trace to this change. The decision
is the owner's in
[#2481](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498)
(point 4: a bot in an organization is a principal of its own and never
opens its owner's mailbox) and its
[addition](https://github.com/garamsh/garam/issues/2481#issuecomment-7654670161)
(a cross-bot open is written to the bot's record and shown to the
organization).

## Context

- After ADR-0251 garam held mail for an active registered bot and
  nothing read it: the routes that let the owner's session list, take
  and answer it were removed on purpose, since the owner's session is
  not the bot.
- Existing credentials do not fit. An agent token is minted by an
  assignee for an agent record (ADR-0100), and an instance's token is
  exchanged for a key an app holds (ADR-0184, ADR-0192). A registered
  bot has neither an assignee nor an installation: it is a record the
  owner's desktop hands over, with no key of its own.
- The desktop holds the bot, so the secret has to reach the desktop, and
  garam must not be able to read it afterwards or keep a copy anyone
  could use.

## Decision

1. **A registered bot has one credential: a 256-bit secret that garam
   keeps only as its SHA-256.** It carries the prefix `garam_rbt_` so a
   scanner finds it, is presented as `Authorization: Bearer <token>`,
   and is read against the record on every request, as an agent token
   is (ADR-0100). It is not a session, not a JWT and not an exchange of
   a key: nothing in it can be used to act as the owner or as any
   other principal. It is not a Claude subscription token and garam
   stores none.
2. **It opens this bot's mail and access routes and nothing else.** The
   routes are under the registered bot:
   `/orgs/{org}/registered-bots/{slug}/mail` (list what waits),
   `…/mail/{mail}/taking`, `…/mail/{mail}/reply` and `…/access`. A
   session, the owner's included, is refused on them as
   unauthenticated, so the owner cannot read the mailbox from garam.sh,
   and a credential of another bot, or of another organization's, is
   not found. There is no mail route under `/me`. The owner's session
   keeps reading and ending the registration and nothing of the mail.
3. **The owner collects the credential once, after the registration is
   active.** `issueRegisteredBotCredential` is the registration owner's
   call on an `active` registration; it answers the secret in that one
   response with `Cache-Control: no-store`, and it cannot be read
   again. The first collection is the only free one: a later
   `issueRegisteredBotCredential` is a rotation, which revokes the old
   credential at once and writes an entry with target `credential` to
   the bot's access record (decision 5), in the same transaction, so a
   credential is never minted silently and the organization reads who
   rotated it and when. Rotations are capped at 1000 a bot. The issue
   locks the registration row, so an end and an issue cannot
   interleave and leave a credential beside an ended registration. An administrator accepting the registration does not
   receive it, since the person who accepts is not the bot's side of
   the handshake, and garam cannot hold the secret to hand it over
   later. The credential therefore arrives on the owner's desktop,
   where the bot runs, which ADR-0251 decision 6 already tells the
   organization about a bot on a member's PC.
4. **The credential ends with the registration.** It stands for the bot
   only while the registration is `active`:
   - ending (`endBotRegistration`, by the owner or an administrator)
     deletes the credential in the same transaction that sets the
     state;
   - removing the registrant, or the registrant leaving, deletes the
     registration by the foreign key to their membership (ADR-0251
     decision 10) and the credential with it;
   - an organization that is deleted takes it by the same cascade.

   Authenticating also joins the state, so a credential row that
   somehow outlived the state is refused. The credential is found by
   the SHA-256 of a 256-bit random secret in an indexed lookup rather
   than compared in constant time: a hash of a secret with that much
   entropy leaks nothing a timing difference could help guess.
5. **The access trace has a table and a route.** The desktop writes an
   entry, with the bot's credential, when the owner or a personal bot
   acting for the owner opens this bot's mailbox or chat: an actor
   (`owner` or `personal_bot`), a target (`mailbox` or `chat`) and the
   time the desktop opened it. It is the desktop that knows, since the
   open happens on the PC; garam records what it is told and enforces
   nothing there (ADR-0251 decision 6). An entry with an unknown actor
   or target, or a time more than five minutes ahead or more than a
   year behind, is refused; a bot cannot write the `credential` target,
   which only a rotation writes. The writer is the party being audited,
   so the trace holds what the desktop reports, and the organization
   reads it as that and not as proof. Writes are limited so a flood
   neither erases nor hides entries: a credential writes at most 60
   entries a minute (429), a bot's record holds 10000 entries it wrote,
   and past that further entries are refused with 429 and the
   registration's `traceFullAt` is set, which every read of the
   registration returns, so the organization sees a full record and not
   a quiet one. Nothing is dropped, and a rotation is written beside a
   full record. garam has no update or delete path for an entry, and the
   database does not enforce that beyond the cascades.
6. **The organization reads it.** `listRegisteredBotAccess` asks
   `iam:bot.register`, the administrators who accept registered bots
   (ADR-0251 decision 4), newest first and paged by time. A member
   without it, the bot's owner included, finds the registration not
   found. Entries stay after the registration ends, with the record and
   mail the organization keeps (ADR-0251 decision 10), and go with the
   registration when its registrant leaves.

## Consequences

- The desktop (#2776, #2781) holds one secret per registered bot and
  calls these routes with it; until it exists nothing calls them.
- A bot that wants a new secret, or has lost it, asks its owner for
  another: the owner's session rotates it, and the organization reads
  that it did.
- A holder of the credential on a member's PC, the owner included, can
  read that bot's mail. That is the exposure ADR-0251 decision 6 states
  to the organization before it accepts, and it is why the trace exists.
- The credential is checked against the database on every request. The
  routes are low volume, and a revocation takes effect at once.

## Signs the decision was wrong

- Desktops cannot keep the one-time secret and owners reissue it often:
  the handshake needs a way to hand it over that garam does not store.
- A registered bot needs to call routes beyond its mail and the trace,
  such as the organization's data (#2777): it would need a token with a
  lifetime and an audience, as an agent token has, and not this
  secret.
- Administrators need the trace to cover reads of the mail the bot
  itself performs, which this record does not hold.
