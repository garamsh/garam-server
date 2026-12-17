# ADR 0273: The desktop's Admin reads and decides an organization's bot requests, access log and invitations, and its Bots detail embeds the registered bot's screen

> Status: accepted; amends ADR-0269 (what Admin holds, and what an active registration's detail shows)
> Date: 2026-12-13

Decided for garamsh/garam#2838 and #2842 (part of #2808, mockup 8). Mockup 8 wins
over the issue body where they differ (#2460).

## Context

- ADR-0269 left three things out of the desktop's Admin because the core
  bound none of the administrator's routes for them: the organization's
  bot requests and registrations, the access log, and the invitations to
  the organization.
- The platform answers each: `listBotCreationRequests`,
  `requestBotCreation`, `withdrawBotCreationRequest`,
  `listBotRegistrations`, `getBotRegistration`, `inviteBotRegistration`,
  `approveBotRegistration`, `endBotRegistration`,
  `listRegisteredBotAccess`, `listAuditRecords`, `listInvitations`,
  `createInvitation` and `revokeInvitation`. Each is authorized by the
  platform and the policy service for the caller (#2481): the data of an
  organization is checked by the organization's server.
- `RegisteredBotService` and `BotRequestService` bind the person's side
  only: what a member offers, answers and accepts.

## Decision

1. **`AdministrationService` gains the administrator's side.** Its
   `Account` interface gains `Oversight`, which `AccountAdministration`
   implements over the account client: bot requests (list, ask,
   withdraw), registrations (list, read one with its SOUL, invite,
   approve, end), the access of a registered bot, a page of audit
   records, and invitations (list, make, revoke). The service adds no
   permission check of its own: a refusal of the organization is the
   answer and no partial list is made of it.
2. **Admin lists Overview, Members, Groups, Bots and clusters, Requests,
   Access log and Settings.** Invitations are part of Members, as in
   mockup 8, where an invited person is a row of the members' list.
3. **Requests.** An application a member offered (`requested`) shows
   who applied, where the bot would run and its isolation, and is
   accepted after the administrator reads its SOUL, or declined. The
   approval names the SOUL version read, so what is accepted is what was
   read; the platform refuses another with 409 and the page shows it.
   An invitation that waits can be cancelled, and a request to create a
   bot that waits can be withdrawn. A member is invited to register a
   bot, or asked to create one from instructions the administrator
   writes. Weak isolation is shown and not blocked (mockup 8).
4. **Access log.** The log merges the access trail of every registration
   that was active or ended, newest first and at most 100, because the
   platform answers one registration at a time. The reads run side by
   side, four at a time. A registration whose log is not answered is
   named with its reason and the rest of the log stands; the list of
   registrations is the organization's to refuse, and its refusal
   stands whole. The Admin reads the log once for the Overview and the
   Access log together. The audit records are read a page at a time
   with the token the previous page answered.
5. **Invitations.** An invitation is made with the role admin or member.
   Its token is a bearer secret the platform answers once, so the page
   shows it once, when it is made, and the list shows the role and the
   expiry only (ADR-0136). An unused invitation is revoked.
6. **Overview and People show what these give.** Overview counts the
   applications that wait and the invitations that wait, lists what needs
   the administrator and the latest openings of a bot. People tells an
   administrator how many invitations wait and opens Members.

7. **An active registration's detail embeds the bot's screen.** Where
   this PC holds the bot of an active registration, Bots shows, under
   one strip with the registration (bot-hours, isolation, whether the
   key is held, ending it), the `BotScreen` the You space shows: the
   chat, Work and Settings, with Pause or Resume in its header.
   ADR-0269 opened the bot in the You space instead, because the bot
   screen needs the shell's undo of a pause and its list of the PC's
   bots. The shell already holds both, so it passes them to Bots
   (`bots`, `botsChanged`, `paused`); nothing is lifted out of it, and a
   pause from an organization's Bots is undone by the same toast. The
   Open-the-bot button is retired. Where the shell's list no longer
   holds the bot, the screen says so, as it does in the You space.

## Consequences

- The desktop has two reads of one registration list: the person's own,
  kept on this PC by `RegisteredBotService`, and the organization's,
  read live by `AdministrationService` and never stored.
- The access log costs a read for each registration that was active. The
  cap of 100 entries bounds what the page shows, not what is read; an
  organization with many registered bots would want the platform to
  answer the organization's log in one call; that is a platform route
  and is asked in #2850.
- The bot's chat in an organization's Bots is the bot's one chat
  (ADR-0265), the same one the You space shows.
- Accepting an application makes the registration active on the
  platform; the owner's PC learns it at its next read of its
  registrations (ADR-0258).
