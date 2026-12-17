# ADR 0289: The desktop Inbox holds messages in a thread for each counterpart and notifications, and Chat lists only the bots I run

> Status: accepted; amends ADR-0264
> Date: 2026-12-13

Drafted for #2880, part of mockup 14 (#2460,
`docs/plans/2026-12-13-frontend-mockup-14.md`, screens `01-chat` and
`02-inbox`).

## Context

- **What the owner decided** (#2465 comment 7663696714). A message, like
  a text, goes to anyone and waits in their Inbox while they are off; a
  chat is with a bot I run and answers at once. Inbox holds messages,
  sent and received together in a thread for each counterpart, and
  notifications, which point to where something happened. The word
  "mail" is gone; the first release sends no external email.
- **What ADR-0264 built.** Chat was one chat for each bot or person, and
  its composer sent a chat or a mail. Inbox was a mailbox chosen in a
  select, the filters All, Needs you and Mail, and the mail received.
- **What the hub holds.** The owner, this PC's bots and the
  correspondents standing for an organization (ADR-0258). Mail wakes
  nobody: a bot reads it at its next task, whose input counts its
  unread mail, or when an automation has it read its Inbox. Nothing
  keeps a person's Inbox, or another PC's bot's, off this PC.

## Decision

1. **Chat lists only the bots the owner runs,** on this PC or a cluster;
   its + finds only them, and a notification naming anyone else opens no
   chat. Its composer sends chat alone: the Chat and Mail switch is
   removed. This amends decision 1 of ADR-0264.
2. **Inbox has two parts, Messages and Notifications,** tabs at the top
   of its column with a count each: the threads with unread messages,
   and what needs the owner. This replaces decision 3 of ADR-0264.
3. **Messages are a thread for each counterpart,** the latest first,
   what the owner sent and received together, read through
   `MessageService.Exchanged`, which answers the mail a participant sent
   or received in order, what it sent reading as read. Opening a thread
   marks its unread messages read. The thread is answered in place, and
   the column header's pencil writes a new message to a bot of this PC.
   `MessageService.Inbox`, which answered only the mail received, is
   removed from the page's bindings; the bots' `list_inbox` keeps the
   service's `Inbox`.
4. **A bot of this PC is shown as "Checks later",** because a message
   wakes nobody; its thread offers Talk in Chat for an answer now. The
   mockup's "Answers now" is not shown, as it would promise a wake that
   does not happen (#2880, needs-sauce).
5. **Notifications are links to where something happened.** The grant
   requests and the held messages are pinned on top under "Needs you",
   answered in place as before; under "Earlier" is each bot whose chat's
   last word is its own, which opens that chat at its message.
6. **Other inboxes on this PC,** at the foot of the column, opens a
   bot's own threads, read only: no reply, no new message, nothing
   marked read, and its opening recorded as before (ADR-0270).
7. **The screens say "message", never "mail",** and "Inbox" for a
   mailbox (`ui-words.md`). Internal names (`KindMail`, `SendMail`,
   `mail.send`, the bots' `send_mail` and `read_mail`) stay.
8. **A person, and a bot on another PC, wait for a platform Inbox.** The
   hub has no way to keep their messages while their PC is off, so this
   decision builds Inbox on what this PC holds and leaves that store,
   its API and a bot's scheduled read to an issue of their own (#2880,
   needs-sauce).

## Consequences

- One place answers who wrote to the owner and what waits for them.
- A bot's chat answer shows in Notifications until the owner writes in
  that chat again.
- Messages to people and to other PCs' bots are not possible until the
  platform keeps an Inbox for them.

## Signs the decision was wrong

- Owners expect a message to their own bot to wake it, and write in
  Inbox where Chat would answer.
- The Earlier notifications grow too long to read without a read state
  of their own.
