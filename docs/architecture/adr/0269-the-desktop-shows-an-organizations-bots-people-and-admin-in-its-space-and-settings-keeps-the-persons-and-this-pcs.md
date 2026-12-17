# ADR 0269: The desktop shows an organization's Bots, People and Admin in its space, and Settings keeps the person's and this PC's

> Status: accepted; amends ADR-0261 (the screens of an organization's menu) and ADR-0241 (where the members are managed)
> Date: 2026-12-13

Decided for garamsh/garam#2808 (the organization space of mockup 8),
#2798 and #2794. Mockup 8 wins over the issue bodies where they differ
(#2460).

## Context

- ADR-0261 gave an organization's space a menu of Chat, Documents,
  Products, Bots, People and, for an owner or admin, Admin. Until now
  Bots showed the owner's own bot, and People and Admin opened sections
  of Settings: the organization's members, groups, permissions and
  computers, with This PC here and the person's membership.
- ADR-0268 retired the owner's own bot from an organization, so the only
  bot an organization has of a PC is a registered one.
- The platform answers what the screens read: the members of an
  organization, its clusters and bots, the registrations of a bot
  (ADR-0258) and the bots an organization asked a person to create.

## Decision

1. **Bots is the organization's registered bots on this PC.** Its column
   groups the active registered bots and, under Waiting to join, the
   registrations that wait for an answer (offered, invited) and the bots
   the organization asked the person to create. A registration shows
   where it stands, where it runs and whether it holds its key, opens
   the bot in the You space, and ends: the registered bot is removed
   from this PC and the bot it was offered from is not touched. An
   invitation is answered with one of the owner's bots, whose name and
   SOUL cross and nothing else. The header's + offers a bot to the
   organization. **The person chooses where the bot works** when they
   offer it and when they accept an invitation: one of the workspace
   kinds this PC can run, or the PC's default (ADR-0253). The kind is
   kept with the registration (migration
   `0041_registered_bot_workspace_kind.sql`), the bot is made in it, and
   the organization is told whether that place is isolated or on this
   PC. This was a fork in #2798 and the PM decided it. A request to create a bot shows its name and its SOUL,
   which never change, and is accepted or refused through
   `BotRequestService`.
2. **People is who is in the organization.** The members with their
   roles, and the person's own membership with leaving, filtered to All,
   People or Bots. The bots it lists are the organization's active
   registered bots on this PC, each with a Bot badge: a directory of
   every bot of the organization would need organization routes a
   member may not read. An owner or admin is offered the way to
   Admin's members at the foot of the column.
3. **Admin is for an owner or admin and holds an overview, members,
   groups, bots and clusters, and settings.** The overview counts the
   people and the bots, says how many bots work on this PC, shows the
   month's bot-hours against the limit (`getBotUsage`, which the core
   binds), and links to the organization's Products, which
   Admin has no tab of its own for (#2460). Members and groups are the
   screens ADR-0241 gave, moved here. Settings holds leaving the
   organization and the permission rules.
4. **Settings keeps the person's and this PC's sections and joining.**
   The organization's group of Settings is gone; Join / Create is listed
   where the person has no organization or asked for it.
5. **A page-side hide is a courtesy.** The platform refuses a member the
   administrator's routes whatever the page shows, as before.

## Consequences

- The organization's screens are reachable only from its space.
- Bot usage is on Admin's overview and on Bots, because the core binds
  `getBotUsage`. Requests, the access log and the invitations of an
  organization are not on Admin: each needs `AccountAdministration`
  methods and bindings the desktop core does not have yet (#2838).
- The Bots detail shows the registration and opens the bot in the You
  space, where its chat, work and settings are; it does not embed them,
  because the bot screen needs the You space's undo of a pause.
- A person who accepts a request to create a bot makes the platform
  create it for the organization. Hosting it on this PC, with its own
  keys, needs an enrollment the desktop does not have; that is its own
  issue.
