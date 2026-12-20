# ADR 0279: A registered bot reports its own presence with its credential, and its page shows its dot and what it was given

> Status: accepted; superseded in part by
> [ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
> (decision 4: the caller who moves a bot's item is one holding
> `iam:bot.pc-host` on it, its owner through the bot-owner role)
> Date: 2026-12-13

Drafted for #2853, a follow-up of #2820. It completes
[ADR-0278](./0278-an-organization-shows-whether-its-members-and-bots-are-online-and-what-each-was-given-to-do.md),
which left a bot offline for want of anyone to report for it and left
its page without "Working on".

## Context

ADR-0278 keeps presence per participant and lets a member report for
themselves or for a registered bot they own. Nothing did the second: a
registered bot runs on its owner's PC under a credential of its own
([ADR-0255](./0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md)),
and the desktop carries its mail with that credential every 30 seconds.
An agent, the other kind of bot, authenticates to the machine listener
and reaches no route that writes presence. The people-and-bots list
therefore drew every bot offline, which is a claim nobody made.

## Decision

1. **A registered bot reports itself with its own credential,** at
   `PUT /orgs/{org}/registered-bots/{bot}/presence`, with the status
   alone in the body. It is the same store, the same 90 seconds a report
   holds and the same write floor as a member's report (ADR-0278
   decision 1). The credential is the whole authority: a session never
   reports here, a credential of another bot finds the bot not found,
   and a registration that is not active is not found, so a credential
   that outlived its registration reports nothing.
2. **The desktop reports each active, credentialed registered bot
   online every 30 seconds while it runs,** in the round that already
   carries the bot's mail. Nothing says offline when the PC closes: the
   report ages out in 90 seconds. A registration that fails to report
   does not stop the others, and the failure is logged and tried again
   next round. The desktop reports no `away`: it knows only that it is
   running the bot.
3. **An agent is not shown a dot.** (Superseded by
   [ADR-0280](./0280-an-agent-reports-its-own-presence-under-its-execution-fence-and-a-member-sets-their-notifications-from-the-web.md):
   an agent reports and is shown one.) No route lets an agent report its
   presence, and a dot that can only ever say offline says something
   untrue. People draws none on an agent's row. An agent still holds
   work, which the API reads and gives. A route for an agent to
   report belongs on the machine listener and needs a credential
   decision of its own (#2860). The agent's own page draws no dot
   either.
4. **A registered bot's page shows its dot and "Working on".** The
   registration page of an active bot shows the bot's dot in the header
   and the same "Working on" the person's page does: its items, the
   open ones first, the form to give work where `iam:work.give` is
   allowed, and the states an item can move to where `iam:work.update`
   is allowed and the caller is the bot's owner or gave the item
   (ADR-0278 decision 6). A registration that is not yet active is not
   a participant, so its page asks for neither. A read refused or never
   answered is said (ADR-0278 decision 10).
5. **Giving and moving work refreshes every page that shows it:**
   People, the agents' pages and the registered bots' pages.

## Consequences

- **A bot is as online as its PC.** A bot on a cluster has no desktop to
  report it, so it stays unreported until an agent can report for
  itself (#2860, done by ADR-0280).
- **People does not list registered bots.** They are reached from the
  Bots screen, where the dot is; adding them to People's list is a
  decision about that list, not this one.
- **The desktop reports online even when a bot is idle.** `away` and
  `offline` for a bot the owner has paused wait for the desktop to know
  that.
- **One more route takes the bot's credential,** so
  [ADR-0255](./0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md)'s
  statement that the credential reaches only its mail and access routes
  now includes this one. The route is listed in the feed's write
  classification as one no trigger watches.

## Declined

- **Reporting for a bot with the owner's session** (ADR-0278's `who`).
  It stays for a client that has no credential for the bot, but the
  desktop does not use it: the owner's session is not the bot's, and
  ADR-0255 keeps the two apart.
