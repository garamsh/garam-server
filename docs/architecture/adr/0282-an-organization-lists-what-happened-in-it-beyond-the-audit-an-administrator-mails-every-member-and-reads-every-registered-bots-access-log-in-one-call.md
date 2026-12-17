# ADR 0282: An organization lists what happened in it beyond the audit, an administrator mails every member and reads every registered bot's access log in one call

> Status: accepted
> Date: 2026-12-13

Drafted for #2839 and #2850, under #2809 and the owner's mockup 8
(`Org`). It amends
[ADR-0271](./0271-admin-holds-an-overview-members-bots-and-requests-and-people-is-a-directory-of-the-organizations-people-and-bots.md)
in one place, what Recent shows, and
[ADR-0273](./0273-the-desktops-admin-reads-and-decides-an-organizations-bot-requests-access-log-and-invitations-and-its-bots-detail-embeds-the-registered-bots-screen.md)
in another, how the desktop reads the access log.

## Context

- Overview's Recent was built from the one record the platform had, the
  policy service's audit (ADR-0176): policy writes and denials. Mockup 8
  shows a member who joined, a bot registered and a mailbox opened, and
  a header action, "Mail everyone", which no route backed.
- The facts Recent wants are already recorded where they happened: a
  member's `created_at`, an invitation's `accepted_at`, a registration's
  `decided_at` and `ended_at`.
- The platform answers an access log one registered bot at a time
  (`listRegisteredBotAccess`), so the desktop made one read per
  registration and merged them (ADR-0273); the cost grew with the
  organization.
- The organization's data is checked by the organization's server
  (#2481), and an administrator's act is the organization's to refuse.

## Decision

1. **An organization's events are read, not copied.** `listOrgEvents`
   answers a member who joined, an invitation accepted, a registered bot
   registered, a registration ended, and mail sent, newest first, each
   with the principal it concerns, a detail (the role, the bot's name,
   the mail's subject) and when. One query reads them off the tables that
   hold the facts, so the list cannot drift from them and no table of
   events needs a writer in every code path. A member who came in by an
   invitation is that invitation's event and not a second one. A policy
   write or denial is the audit's and is not here.
2. **Mail to every member is kept in `org_mail`** (migration 000134): one
   row for the mail, with a subject of up to 200 characters and a body of
   up to 32 KiB of text without control characters, and one
   `org_mail_recipients` row for each member the organization has at that
   moment, written in the same transaction. A member who joins later
   does not read it, one who leaves keeps what they were sent, and the
   sender is a GRN, not a foreign key, so the mail outlives the sender's
   membership. Bots are not members and are sent none: their mail is
   their own (ADR-0255). `sendOrgMail` answers how many members it
   reached; `listMyOrgMail` is how a member reads what reached them,
   from every organization, 100 at most newest first, older by `before` and `beforeId`.
3. **Two permissions decide, `iam:event.read` and
   `iam:mail.send`,** granted to owners and administrators and
   checked per organization by the organization's server (#2481). A member
   and a stranger are refused with 403, nothing is kept by a refused
   send, and the refusal is recorded like any other (ADR-0176). Reading
   one's own mail asks for no permission: it is a read of one's own.
4. **The organization's access log is one read.**
   `listOrgRegisteredBotAccess` answers the entries of every registered
   bot of the organization, active or ended, newest first, with the bot's
   name, at most `limit` (100 at most and by default), older by `before` and `beforeId`.
   It is authorized as `iam:bot.register`, the action of the per-bot read,
   so the administrators who accepted the bots read it and a member does
   not; `listRegisteredBotAccess` stays for one bot. The desktop's
   `administration.Service.BotAccess` makes this one call and the
   per-registration fan-out is removed.
5. **Overview shows the events with the audit's and sends the mail.**
   Recent merges the newest five of both, by time. A read that was
   refused or not answered is said and is never shown as an empty
   list. "Mail everyone" is the header's first action: a dialog with a
   subject and a message that names the act on its button, stays open on
   a refusal and says how many members it reached.
6. **Every word is from the catalogue** (ADR-0256), in English and
   Korean: `admin.overview.mail*`, `admin.overview.event*` and
   `admin.overview.subject.events`.

## Consequences

- Recent grows by what the organization's tables already hold, with no
  writer to keep in step. What they do not hold is not listed: a member
  who left, a role that changed and a bot's rename have no event, and
  one is added by recording it where it happens, not here.
- A mailbox opened is in the access log (decision 4) and not yet among
  the events: the two reads are different records with different
  retention, and Recent reads the events. The desktop's Overview, which
  reads the access log, shows it.
- The mail is kept and read in the platform and is sent to no one's
  email address: notification email is #2862's and comes after the first
  release, so nothing here sends outbound mail or holds a transport
  address or credential.
- A member's mail is read in the desktop Inbox and in a console screen
  ([ADR-0308](./0308-a-member-reads-the-mail-an-administrator-sent-to-every-member-in-the-desktop-inbox-as-a-notification-and-in-a-console-screen-under-people.md)),
  both over `listMyOrgMail`.
- A page of events, mail or access log is reached by `before` and
  `beforeId`, the time and id of the oldest entry held, and the order is
  time then id, newest first: entries of one instant are neither skipped
  nor repeated. A client that sends `before` alone excludes what shares
  that instant, as the per-bot access read does.
- The migration adds two tables and drops nothing; its down script drops
  both.
