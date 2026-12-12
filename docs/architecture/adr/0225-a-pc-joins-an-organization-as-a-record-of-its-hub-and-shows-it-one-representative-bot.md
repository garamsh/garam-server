# ADR 0225: A PC joins an organization as a record of its hub, and shows it one representative bot

> Status: accepted
> Date: 2026-12-11

Drafted for #2481, which reserves no number: 0225 is the next free one
on `dev` and in the open pull requests.

## Context

- **What the first release now holds.** The owner widened it
  ([discussion 9](https://github.com/garamsh/discussions/discussions/9),
  "garam 첫 판 범위"): a person makes an account and an organization
  on garam.sh, and the desktop app joins it. Board #2343's lead
  decisions D2 (no accounts, the local OS user is the one owner) and D4
  (a local hub owns participants, products and the rest) were written
  for a release with no organization, and
  [ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 3 says the one person "is not signed in to anything".
- **What the owner decided of joining** (#2465, decisions of
  2026-12-11). A desktop is a personal device and meets an
  organization only through an inbox. The person joins the
  organization first and then connects their desktop. The organization
  sees the desktop as one representative bot, by default the personal
  assistant and changeable in the desktop's settings, whose inbox takes
  everything the organization sends the desktop. Other bots are not
  seen unless the owner publishes them. The organization can mail the
  representative and the published bots and nothing else. A desktop
  joins several organizations, each with its own settings; the app
  chooses between "this PC only" and the joined ones; leaving keeps
  this PC's bots and documents. The desktop works fully with no
  organization.
- **What is built.** The app signs in to garam with the device grant
  and lists the person's organizations (`internal/account/`,
  [ADR-0120](./0120-a-person-signs-the-cli-in-by-the-device-grant-and-holds-a-server-side-session-as-a-bearer.md)).
  The sidebar's organization list, from #2460, keeps the chosen
  organization in the web view's local storage. The hub composes its
  identifiers as `grn:local/...` and keeps the bare identifier in every
  row, so that joining rewrites none (ADR-0219 decision 4).

## Decision

1. **Joining is a record of the hub, not a move of it.** The hub stays
   on the PC with its one SQLite database, and stays the source of what
   this PC's bots, chats, documents and automations are. Joining keeps
   one row per organization: garam's identifier for it, its name, when
   this PC joined, the representative the owner chose, and the bots
   published to it. A domain package, `internal/organization/`, owns
   them beside the others of ADR-0219 decision 1, and like them it
   imports no Wails, no daemon and not `internal/account/`: the app
   gives it the account through an interface of its own.

   > Amended by [ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md): what the organization
   > holds of this PC is no representative and no published set. The
   > PC offers a bot to an organization one at a time, handing over its
   > SOUL alone; the row keeps the organization's registrations of this
   > PC's bots, not a representative.
2. **Only an organization of the signed-in account is joined.** Joining
   reads the account's organizations from garam's public API at that
   moment and refuses one it does not list. Membership is garam's,
   so the PC records no membership, role or session of its own, and
   creating an account or an organization stays on garam.sh (#2460
   section 7).
3. **The representative is the owner's choice or a default the hub
   answers.** The row keeps the bot the owner chose, or nothing. With
   nothing kept, the hub answers the first bot whose role is the
   default assistant role, else the first bot, else none, ordered by
   identifier, so a PC that joins before it has a bot is represented
   by the first one made. A published bot is one of this PC's bots and
   never the representative.

   > Superseded by [ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md): the organization sees no
   > representative of a PC and mails none. It addresses a registered bot
   > by its own GRN, and the one representative is dropped from what
   > garam holds.
4. **The current organization is the hub's.** One row keeps the
   organization the app works in, or none for this PC only; joining
   makes the joined one current, and leaving the current one returns
   to this PC only. The page reads it through the core, so an
   organization's settings and, by #2482, its products follow the
   same choice in every window.
5. **Leaving forgets the record and nothing else.** The row, its
   published bots and the current choice go; this PC's bots, chats,
   documents, automations and connectors stay, since none of them
   belongs to the organization.
6. **The owner stays the hub's one person.** Signing in to garam.sh
   does not make the owner a second participant or change any
   identifier: ADR-0219 decision 4's `grn:local/...` stays what the
   hub's rows compose, and an organization reaches this PC's bots by
   what decision 7 leaves to a later decision.
7. **How the organization reaches the representative's inbox is
   decided apart.** garam does not yet know a PC's representative: the
   record is this PC's alone. Registering the representative with
   garam as a member the organization can address, and carrying the
   organization's mail into its inbox over a connection the desktop
   opens (#2465, the desktop opens no inbound connection), is #2501.

   > Decided by [ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md): the organization's mail goes to
   > a registered bot, not into the owner's inbox, and the owner's
   > session is not the bot's credential (#2775). The owner cannot read
   > the registered bot's mailbox from garam.sh.

This amends ADR-0219 decision 3 in part: the one person may sign in to
garam.sh and join its organizations, and is still the hub's only
person. Board #2343's D2 and D4 stand for everything else: the trust
boundary is still the OS user, and the hub still owns this PC's
records.

## Consequences

- The sidebar's organization list moves from local storage to the
  core's `OrganizationService`; until the page does, the two can
  disagree, and the core is the record.
- A PC that joins an organization is not yet seen by it: no mail
  arrives until #2501 is built.
- Products that belong to an organization (#2482) name it by the same
  identifier the join row keeps.
- A person removed from an organization on garam.sh still finds it
  joined on the PC until they leave it there; the join reads
  membership once.

## Signs the decision was wrong

- People expect to see the organization's members, groups or documents
  in the desktop app, which needs the organization's data on the PC
  rather than one row.
- Owners ask for a different representative per kind of mail, so one
  representative is too few.
- Membership changes on garam.sh need to reach the PC at once, so
  reading it at the join is too rarely.
