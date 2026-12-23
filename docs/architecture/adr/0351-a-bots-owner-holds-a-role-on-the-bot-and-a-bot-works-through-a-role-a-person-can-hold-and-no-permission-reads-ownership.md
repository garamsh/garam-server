# ADR 0351: A bot's owner holds a role on the bot, a bot works through a role a person can hold, and no permission reads ownership

> Status: accepted; superseded in part by
> [ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
> (the opening rule that an owner is a person, and decision 3 for
> a call a bot makes); what the worker role holds added to by
> [ADR-0394](./0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md);
> who reads a bot's memory superseded by
> [ADR-0393](./0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
> decision 10
> Date: 2026-12-20

Drafted for garamsh/garam#3155, item 2, under the owner's decision of
2026-12-16 on that issue. That decision has one rule: a principal is a
person or a bot, an owner is a person, and a permission is a role a
principal is granted. Only what a policy allows is allowed, the rule is
the same for a person and a bot, and ownership marks who answers for a
bot and who may stop it, nothing more.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

Before this record, three paths decided outside the policy service by
comparing a request's subject to a stored owner.

- **Registration.** `ownedRegistration` in
  `platform/internal/api/registration.go` let a registered bot's owner
  revise its SOUL and set its isolation. The store's queries filtered by
  `owner_grn`, so an owner's request reached only their own row. The
  credential route did the same. `ownerOrRegistrar` let the owner read
  or end the registration, or anyone holding `iam:bot.register` on the
  organization.
- **Cowork memory.** `memoryCall` in `cowork_bot.go` let a bot's owner
  read the bot's memory (ADR-0295 decision 4) by checking the
  registration's owner.
- **Presence and work.** `ReportPresence` and `ChangeWorkItem` in
  `presence.go` let a member report for an active registered bot, or
  move a work item assigned to it, when the presence store's
  `BotOwner` named them (ADR-0278 decisions 2 and 6, ADR-0279 decision
  4).

The policy service held the other half. Four system policies permitted
an `Iam::Bot` what no role gave it:

- `bot-cowork-work`: `document.read` and `document.write` (ADR-0295
  decision 3)
- `bot-product-work`: `product.read` and `product.work` (ADR-0275)
- `bot-message-send`: `message.send` (ADR-0024)
- `bot-pc-actions`: `bot.tool-call`, `bot.site-reach` and
  `bot.secret-use` (ADR-0248 decision 3)

Each permit was scoped by `principal is Iam::Bot`, so a bot held
permissions no person could be granted, and a person who owned a bot
held permissions no role named. Neither shows up in an access report
or a policy, and neither can be narrowed or widened the way a role
can.

The coordinator settled two questions for this change:

- The owner gets a role of their own on each bot. The organization's
  owner and admin roles still do not reach a bot's SOUL, credential or
  memory.
- A bot does not get the member role. Member carries `bot.create` and
  `bot.rename`, which would open a path for a bot to make bots. The
  four bot-only permits become one ordinary role, which a person can
  also hold.

## Decision

1. **A bot works through the worker role, which a person can hold
   too.** `role-worker` is a role group in `iam.cedarschema` holding:
   - `document.read` and `document.write`
   - `product.read` and `product.work`
   - `message.send`
   - `bot.tool-call`, `bot.site-reach` and `bot.secret-use`

   The template `role-org-worker` links it at organization scope, like
   owner, admin and member. The platform writes a worker link for every
   live bot:
   - each organization bot (`bots`)
   - each live Bot declaration
   - each active registration

   Nothing outside the role permits a bot those actions. An
   organization narrows a link with a forbid, as it narrows any role.
   The role names nothing on `Iam::Bot` that a person could reach, and
   the three PC actions apply only to a bot principal. A person linked
   to it therefore gets the documents, products and messages, and is
   refused the PC actions by the schema.
2. **A bot's owner holds the bot-owner role on that bot.** `role-bot-owner`
   holds:
   - `bot.watch`: reading the bot's memory and activity
   - `bot.pc-host`: revising its SOUL, setting its isolation and issuing
     its credential (new; principal `Iam::User`, resource `Iam::Bot`
     or `Iam::Org`, as `bot.watch`, so it can be asked of an organization
     and is refused there)
   - `bot.register`: reading and ending its registration

   The template `role-bot-owner` (`resource == ?resource`) links it in
   a new scope, `RoleScope::Bot`, which takes only `Role::Owner`. Any
   other role in that scope is refused with `RoleLinkRole`.

   The platform writes the link from the registration's owner to the
   bot when the registration is requested, and keeps it until the row
   is deleted. It holds in every state, so an owner can still read and
   end a registration that is not active. The link's name is
   `link-bot-owner-<hex16 of sha256(bot)>`, so a bot has one owner link
   and a new owner replaces the old one.

   Accepting an offer and inviting still ask `bot.register` on the
   organization, which owner and admin hold. No organization role holds
   `bot.watch` or `bot.pc-host`.
3. **No permission reads ownership.** The platform:
   - asks `bot.pc-host` on the bot for SOUL revision, isolation and the
     credential
   - asks `bot.register` on the bot for reading and ending a
     registration
   - asks `bot.watch` on the bot for reading its memory
   - asks `bot.pc-host` on the bot for reporting its presence and for
     moving a work item assigned to it: whoever runs the bot on their PC
     answers for it, and the owner holds that through the owner role

   The registration store's queries no longer take an owner, and the
   presence store answers only whether a GRN is an active registered
   bot (`ActiveBot`). A refusal
   answers not found, as a row outside the subject's reach did before.
   The bot itself still writes its own memory: that is the subject
   being the resource, not ownership. Ownership stays on the row, and
   only to show who answers for the bot (ADR-0309) and who may end it.
4. **A registered bot is an `Iam::Bot` in every state.** The feed sends
   it from its request, with its organization's parents, so the owner
   link has a resource to name. Only an active registration holds a
   worker link, so a requested, invited or ended bot is refused
   everything a worker does. This replaces ADR-0309 decision 1's
   deletion of a bot that is not active. Its team and project parents
   still come only from active membership.

   A requested, invited or ended registration is therefore an
   `Iam::Bot` whose parents are its `Iam::Org` and `Iam::OrgMembers`.
   Tenant isolation admits it as a principal of its organization. What
   it is allowed is whatever reaches every member of `Iam::OrgMembers`
   without a link: no role does, and an organization `permit` written
   for `principal in Iam::OrgMembers` would. An organization that
   writes such a permit grants it to these bots too.
5. **The links travel as one outbox mark per bot.** The mark kind is
   `Iam::BotLink`, and its id is the bot's GRN. `policy_bot_link_state`
   answers whether the bot holds a worker link and who its owner is.
   The Go sender writes or removes the two links to match that answer.

   Migration `000166_bot_role_links` adds the triggers and backfills
   marks for every existing bot, declaration and registration when the
   feed is enabled. The existing owner of every registration therefore
   gets the owner link on the next delivery, and every live bot gets
   its worker link.
6. **The four bot-only system permits are deleted.** The system tier
   holds 13 policies and 8 templates.

### Rolling back

Migration 000166's down removes the mark kind, its triggers and its
marks, and leaves the worker and owner links in the policy service.
An older policy service does not know the worker role or the bot
scope, so it cannot read those link policies. The order is therefore:

1. Roll the platform back, running 000166's down with the binary that
   holds it. The links stay, and the current policy service goes on
   deciding with them, so bots keep working.
2. Delete the link policies from the policy service's store: the rows
   of `policies` whose `grn` ends in `/iam/policy/link-worker-…` or
   `/iam/policy/link-bot-owner-…` (their `policy_versions` go with
   them). From here
   until step 3 a bot is refused what the worker role held, and an
   owner what the bot-owner role held.
3. Roll the policy service back to a version that holds the four
   `bot-*` system permits.

## Rejected alternatives

- **Link the registration's owner to the organization's owner role
  scoped to the bot.** Reusing `role-owner` at a narrower scope would
  carry the whole owner action set. That includes everything the
  organization's owner and admin can do to a bot, and it blurs what
  this decision keeps apart: an organization's administrators never
  reach a bot's SOUL, credential or memory.
- **Give each live bot a member link.** It is the same rule as for a
  person, but member holds `bot.create`, `bot.rename` and the
  organization reads. A bot would gain more than the four permits it
  held, including making bots. The worker role holds exactly what the
  permits held.
- **Keep the bot-only permits and add only the owner role.** A bot
  would still hold permissions no person can be granted, the rule
  would still differ between people and bots, and no access report
  would show what a bot holds.
- **Keep the owner check in the platform and mirror it in a policy.**
  Two places decide, and the one that is not the policy is the one an
  administrator cannot see or narrow.

## Consequences

- The completion check of #3155 holds: `owner` appears in
  `cowork_bot.go`, `registration.go` and `presence.go` only as data and
  in comments, never in a decision.
- What a bot can do is unchanged. What an owner can do is unchanged:
  read memory, revise the SOUL, set isolation, issue the credential,
  read and end the registration. Both are now roles that an access
  report lists and an organization can narrow with a forbid.
- A person can be linked to the worker role. Nothing links one today;
  the role exists so the rule is the same for both.
- `iam:bot.pc-host` is a new action in the manifest catalogue
  (`lib/grn`, garamsh/garam#3159).
- `Role::Worker`, `RoleScope::Bot` and `ROLE_WORKER` /
  `ROLE_SCOPE_BOT` are new on the wire. A writer that names a role
  outside its scope is refused with `RoleLinkRole` rather than skipped.
- This supersedes in part:
  - ADR-0024: the bot's send permit is now the worker role.
  - ADR-0248 decision 3: the system permit is now the worker role.
  - ADR-0251 decisions 4 and 5: the owner's reach to the registration
    and the SOUL is now the bot-owner role on the bot.
  - ADR-0275: the bot's product permit is now the worker role.
  - ADR-0295 decisions 3 and 4: the bot's documents permit is now the
    worker role, and the owner's memory read is `bot.watch` through the
    bot-owner role.
  - ADR-0278 decisions 2 and 6, and ADR-0279 decision 4: reporting for
    a registered bot and moving its work ask `bot.pc-host` on it.
  - ADR-0309 decision 1: a registered bot is an entity in every state.

## Signs the decision was wrong

- A bot needs a permission that a person in the same place should not
  get. The rule would then have to tell a bot from a person, which is
  what this decision removed.
- An organization wants its administrators to read a bot's memory or
  revise its SOUL. That would mean the boundary kept here, between an
  organization's roles and the owner's, is not the one people want.
- Owner links drift from the registrations, either missing or naming a
  former owner. That would mean one mark per bot is not enough to keep
  the two links in step.
