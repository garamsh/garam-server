# ADR 0278: An organization shows whether its members and bots are online and what each was given to do

> Status: accepted; superseded in part by
> [ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
> (decisions 2 and 6: who reports for an active registered bot or moves
> its work is whoever holds `iam:bot.pc-host` on it, its owner through
> the bot-owner role, not a comparison with its owner;
> a bot may read presence too by
> [ADR-0394](./0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md);
> superseded in part by
> [ADR-0395](./0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
> (decision 1: what runs a participant holds the lease and tells
> changes, `working` among them, not built)
> Date: 2026-12-13

Drafted for #2820, under #2809 and the owner's mockup 8 (`OPeople`). It
amends
[ADR-0271](./0271-admin-holds-an-overview-members-bots-and-requests-and-people-is-a-directory-of-the-organizations-people-and-bots.md)
decision 5 in one place: People shows presence and "Working on", which
that decision left out because nothing recorded them.

## Context

The mockup's People list has a dot on each row (online, away, offline)
and a person's page has "Working on": the items they were given, each
with a state, a title, where it lives and when. Today that data lives
only in the desktop hub. The organization's data is checked by the
organization server (#2481), so the platform needs both as an API of the
organization, and a person and a bot are the same participant, as the
chat already treats them
([ADR-0274](./0274-an-organization-has-a-chat-between-its-members-and-bots-that-the-console-shows-first-in-its-menu.md)).

## Decision

1. **Presence is a report, kept in `org_presence`:** the participant, a
   status (`online`, `away` or `offline`) and when it was reported. The
   status that holds is read against the clock, so a report older than
   90 seconds is `offline` and nobody writes that down. A participant
   who never reported is not listed, and is offline. The server bounds
   how fast a participant's row is written: a report of the same status
   less than 10 seconds after the last write, or a change of status less
   than 2 seconds after it, is accepted and changes nothing, so a client
   with many tabs or a loop cannot make the store write faster than
   that.
2. **A member reports for themselves, or for an active registered bot
   they own.** A bot has no session of its own in the browser, and its
   owner's desktop is what runs it (ADR-0251), so the owner reports for
   it. Reporting for anyone else, for a bot that is not the caller's, or
   for a participant of another organization is refused as not found,
   alike. An agent is a participant who is listed when it has a report,
   but no route yet lets anyone report for one.
3. **Every member reads everyone's presence in the organization,** and
   only that organization's: the list joins the reports to the
   organization's current members, agents and active registered bots, so
   a member who left, an agent that was deleted and a bot whose
   registration ended are not listed, and another organization's
   participants never are.
4. **A work item is kept in `org_work_items`:** the assignee (a
   participant), who gave it, a title of up to 200 characters, the place
   it belongs to (up to 200, optional), a state (`working`, `waiting` or
   `done`) and its times. A new item is `working`. Text is UTF-8 without
   control characters.
5. **Any member reads what a participant was given, and gives work to
   any participant.** The assignee must be a member, an agent or an
   active registered bot of the organization, and one of another
   organization or none is refused as not found, alike.
6. **An item is moved by its assignee, by the member who gave it, or by
   the owner of an assignee bot.** Anyone else, and an item of another
   organization, is refused as not found, so the answer says nothing of
   what exists.
7. **Five permissions decide,** `iam:presence.read`,
   `iam:presence.report`, `iam:work.read`, `iam:work.give` and
   `iam:work.update`, granted to owners, administrators and members in
   every organization and checked per organization by the organization
   server. A caller who is not a member holds none.
8. **The API is five routes:** `GET` and `PUT /orgs/{org}/presence`
   (`listPresence`, `reportPresence`), `GET` and `POST
   /orgs/{org}/work-items` (`listWorkItems`, `giveWork`) and `PATCH
   /orgs/{org}/work-items/{item}` (`changeWorkItem`). The sender and the
   giver are the caller, whatever a body says.
9. **The console shows the dots in three places.** The rail shows the
   caller's own dot beside their account, and the open organization
   reports the caller online while its tab is visible and away while it
   is hidden, every 45 seconds, with nothing said when the tab closes:
   the report ages into offline. A hidden tab says nothing while another
   tab of the same browser has said online within a beat and a half, so
   several tabs do not write away over one another's online. People shows a dot on each person and
   bot. A person's page shows their dot and a "Working on" section: their
   items, the open ones first, a way to give work, and, where the caller
   may move an item, the states it can move to. The header's role
   marker gives way to the dot, and the role stays among the facts.
10. **A read that was refused or never answered is said,** and is never
    drawn as everyone offline or as nothing given. People says a
    refused or unanswered presence read in a banner above the list, and
    a person's page in place of the dot in its header.
11. **Every word is from the catalogue** (ADR-0256), in English and
    Korean: `people.presence.*` and `people.work.*`.

## Consequences

- **A bot's presence is as good as its PC reporting it.** The desktop
  reports a registered bot with the bot's credential, and a bot's page
  shows "Working on" (ADR-0279).
- **Two departures from the mockup.** The mockup gives work from a
  header button and makes "Working on" the page's main content; here
  the form to give work is always open under the list, and "Working on"
  sits in the Overview tab above the facts, because the person page's
  tabs and header are the shell's (ADR-0271) and a header action
  without a dialog primitive would be a second pattern.
- **Agents have no report route.** Only members and registered bots
  report, so an agent is shown no dot (ADR-0279 decision 3).
- **The mockup's "Message" and "Mail" buttons and a red dot are not
  drawn.** Message and Mail belong to the chat and mail screens; the
  status set the platform keeps has no state the red dot would mean.
- **The feed does not watch these tables,** so `reportPresence`,
  `giveWork` and `changeWorkItem` are classified as writes no trigger
  watches.
- **A closed tab is offline after up to 90 seconds,** not at once.

## Signs the decision was wrong

- **90 seconds is too slow to be believed.** The constant is one value
  and a client's interval is half of it; a shorter hold costs more
  writes, not a different design.
- **Members need work that only an administrator can give.** That would
  be a permission of its own, not a change to decision 5.

## Declined

- **Keeping presence in memory.** A restart would show everyone offline,
  and more than one platform process would each know only the members
  who reported to it.
- **Writing offline when the tab closes.** A browser cannot be relied on
  to finish a request as it goes, and the hold already ends it.
