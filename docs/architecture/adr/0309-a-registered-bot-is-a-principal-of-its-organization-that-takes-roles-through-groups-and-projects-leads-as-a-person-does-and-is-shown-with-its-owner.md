# ADR 0309: A registered bot is a principal of its organization that takes roles through groups and projects, leads as a person does, and is shown with its owner

> Status: accepted; superseded in part by
> [ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
> (decision 1: a registered bot is fed as an entity in every state,
> and only an active one holds the worker link); amended in part by
> [ADR-0363](./0363-a-team-is-a-principal-that-is-given-roles-from-its-own-page-a-member-sees-where-each-role-comes-from-and-a-directory-provisions-people-and-teams-by-scim.md)
> (decision 6: a team reaches a registered bot only while its owner
> is in the same team);
> a member's leaving ends their registrations rather than taking them,
> by
> [ADR-0393](./0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
> Date: 2026-12-14

Drafted for #2769, under #2460 and #2481. It completes decision 2 of
the bot ownership decision
([#2481 comment 7653791180](https://github.com/garamsh/garam/issues/2481#issuecomment-7653791180))
on garam.sh, as amended by the identity decision
([#2481 comment 7654545498](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498)),
over the registration model of
[ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md).

## Context

- A registered bot has a GRN of the organization's own bot shape,
  `grn:<org>/iam/bot/<id>`, and calls the platform as itself with its
  own credential
  ([ADR-0255](./0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md)).
  The policy service decides those calls with the bot as principal
  ([ADR-0275](./0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)
  decision 10).
- The policy service knows a principal only through the platform's
  feed. `policy_entity_state` gave an `Iam::Bot` a state for an agent
  and for a declared bot, and none for a registered bot, so the
  service held no entity for it: no parent placed it in its
  organization's `Iam::OrgMembers`, which tenant isolation asks of
  every principal, and no team or project the bot joined could carry
  a role to it.
- Roles reach a principal in garam through groups and projects: each
  carries roles that the platform feeds as scoped role links
  ([ADR-0162](./0162-a-groups-and-a-projects-roles-reach-the-policy-service-as-scoped-links-the-platform-writes-and-a-users-direct-roles-are-removed.md)),
  and a member inherits them as a child of the `Iam::Team` or
  `Iam::Project`. `addGroupMember` and `addProjectMember` already
  admitted a registered bot's GRN, as they admit an agent's; nothing
  ended those memberships when the registration did.
- The lead of a piece of work in garam is a product's manager and a
  process's owner
  ([ADR-0266](./0266-an-organization-keeps-products-with-processes-and-a-board-of-items-and-shows-a-promotion-in-the-store.md)).
  Both already resolve an active registered bot as a participant, and
  an item that reaches a process a registered bot owns mails the bot
  (ADR-0275 decision 10). No separate lead role exists, and none is
  added.
- The organization's screens listed registered bots under their own
  route with the owner's name; the people directory and the team and
  member screens did not show them, and the owner could end a
  registration only from the desktop.

## Decision

1. **A registered bot is a principal of its organization of its own,
   never its owner.** While its registration is active it is fed to
   the policy service as an `Iam::Bot` with the organization's own
   bot's parents: its `Iam::Org`, its `Iam::OrgMembers`, and each
   `Iam::Team` and `Iam::Project` it is a member of. A requested,
   invited or ended registration has no state, so the service deletes
   the entity. Its owner stays a principal of their own, and nothing
   the bot holds passes to the owner or from the owner.
2. **Roles and groups take a registered bot by the organization's own
   bot's path.** An administrator adds it with `addGroupMember` and
   `addProjectMember`, and it takes the roles those carry through the
   scoped role links already fed; there is no second path. Ending a
   registration, and a member's leaving, which takes their
   registrations, remove the bot's group and project memberships in
   the same transaction, by a trigger on `registered_bots`. The
   approval and the end answer once the policy service holds the bot
   as it now stands, and a member's removal once it holds every bot it
   took.
3. **The lead is the product's manager and a process's owner, as for
   a person.** A registered bot is made either exactly as a member is.
   An end leaves a product's manager and a process's owner as they
   are, as a member's leaving does, for an administrator to reassign.
4. **Work for a registered bot reaches its mailbox.** An item at a
   process it owns, and mail a member sends it, are delivered to the
   bot's own mailbox (ADR-0255, ADR-0275 decision 10). The
   organization wakes, creates and changes only its own bots; it never
   wakes, creates or changes a personal bot.
5. **The owner ends a registration on garam.sh too.** The console
   gives a registration's owner the end they have on the desktop,
   calling `endBotRegistration`. The bot and its memory stay with the
   owner; the record and its mail stay with the organization (ADR-0251).
6. **Every screen that shows a registered bot shows its owner beside
   it; only the administrator's screens mark a bot from a person.** The
   people directory, a team's and a project's members, and a
   registered bot's own page name the owner; the screens that only an
   administrator reaches say which entries are bots. A bot is
   registered with an organization, never published to it. The People
   directory's split of people from bots
   ([ADR-0278](./0278-an-organization-shows-whether-its-members-and-bots-are-online-and-what-each-was-given-to-do.md))
   and the type column of a team's and a project's members already tell
   a bot from a person on screens a member reads; they stay as they are
   until #2930 decides them, and a registered bot appears in them as an
   organization's bot does.

## Consequences

- `platform/migrations/000139_registered_bot_principal.up.sql` adds the
  state, the marks and the triggers, and `garam policy-feed start`
  locks and backfills `registered_bots` as it does every other source.
- The system policies ADR-0275 and ADR-0295 wrote for a registered
  bot's product and Cowork work now reach a bot that tenant isolation
  places in its organization, rather than one it refused.
- An administrator can give a registered bot any role a group or a
  project carries, `owner` included. What the bot may do is then what a
  member holding that role may do, decided on the bot alone.
- A group or project membership added for a GRN that is not an active
  registration grants nothing, since that bot has no state; the row
  stays until the group or project removes it, as an agent's does.
- The screens are #2769's second pull request; until it lands the
  console shows a registered bot only under its own route.

## Signs the decision was wrong

- An organization needs a registered bot to hold a role no group or
  project of it should carry, so it makes groups of one bot to give
  one: a direct role binding for a bot was then owed.
- An administrator removes a bot from a team and finds it still
  allowed there, or ends a registration and finds the bot still
  answered as a member: the trigger or the wait missed a path.
- An organization asks for a lead that is not a product's manager or a
  process's owner, such as one over a team: the lead role this
  decision did not add was then owed.
