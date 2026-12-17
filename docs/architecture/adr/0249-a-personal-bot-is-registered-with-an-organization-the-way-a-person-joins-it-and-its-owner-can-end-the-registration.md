# ADR 0249: A personal bot is registered with an organization the way a person joins it, and its owner can end the registration

> Status: accepted
> Date: 2026-12-13

Drafted for #2765, which reserves no number: 0249 is the next free one
on `dev` and in the open pull requests.

## Context

- **What ADR-0225 says.** A PC joins an organization as a record of its
  hub, and the organization sees the representative bot and "the bots
  the owner published". The word is the owner's of 2026-12-11 (#2465)
  and runs through that ADR, `desktop-hub.md` and the app's screens.
- **What the owner decided since**
  ([#2481](https://github.com/garamsh/garam/issues/2481#issuecomment-7653791180),
  decision 2, 2026-12-13). A personal bot is registered with an
  organization by the procedure a person joins it with, not published
  to it. The organization may give a registered bot roles and groups,
  make it a lead and assign it work. Its owner can end the registration
  at any time; the bot leaves the organization's members and the bot
  and its memory stay with the owner. Organization screens show whose
  bot each registered bot is, and only the admin screens mark bot
  against person. Only an organization's own bots are woken by the
  organization directly; a registered personal bot gets the
  organization's work in its inbox (#2465), because it runs on its
  owner's AI account.

## Decision

1. **"Publish" is "register" for a bot and an organization.** What
   ADR-0225 calls the bots published to an organization is the bots
   registered with it. The word changes in the core's types and
   service (`Joined.Registered`, `SetRegistered`), in the page, in the
   bindings and in the documents; the stored rows are unchanged, since
   `organization_bots` already names no verb. No released client calls
   the old names, so no alias is kept. The registered bots never
   include the representative, which stays the organization's one
   address to this PC (ADR-0225 decision 3).

   > Amended by [ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md): there is no representative to
   > exclude, since garam holds none; a registration is one bot, handed
   > over by its SOUL, accepted by the organization and ended by either
   > side.
2. **The owner ends a registration from the bot's own screen.** The
   core's `EndRegistration` removes one bot from one organization and
   touches nothing else: the bot, its chats and its memory stay on this
   PC, its registrations with other organizations stay, and ending one
   that is not held changes nothing. The bot's screen lists the
   organizations the bot is registered with and ends each. The
   representative is not ended there: it is the organization's address
   to the PC, and the owner changes it by choosing another.

   > Amended by [ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md): ending sets the registration's
   > state to `ended` on garam, which keeps the record and its mail with
   > the organization; the bot, its memory and its chats stay on the PC.
   > The representative is not a registration.
3. **The owner is shown with each registered bot.** The overview
   carries the signed-in person's name, empty while nobody is signed
   in or garam does not answer, and the organization's screens in the
   app show it beside each registered bot and on the bot's screen.
4. **What is not decided here.** garam's own model of a registered
   personal bot (a member the organization gives roles, groups and
   leads, and addresses by the inbox rather than by waking) is #2501's,
   which ADR-0225 decision 7 left open. Until it is built, the record
   on the PC is the whole of a registration, and garam's members,
   bots and admin screens have no registered personal bot to show an
   owner for. #2501 carries that, and the owner shown there, as
   scope.

   > Decided by [ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md): the model is a record of the
   > SOUL the owner hands over, with its state, place and isolation, and
   > the organization shows the owner beside it. Mail goes to an active
   > registration and the owner cannot read it from garam.sh.

This amends ADR-0225 decisions 1, 3 and 5 in wording and adds decisions
2 and 3 above; its other decisions stand.

## Consequences

- A person reading ADR-0225 meets "published"; this ADR is what says it
  is read as "registered".
- Ending a registration is local until #2501: the organization stops
  being told of the bot only once that carrier exists.

## Signs the decision was wrong

- Owners want to end a registration for a representative without
  choosing another, which makes the representative a registration too.
- Organizations need the owner's identifier rather than a name, which
  a name from `/me` does not give.
