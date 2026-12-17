# ADR 0321: Chat is between a person and a bot, bots message each other through the Inbox, and the message server marks where a sender stands

> Status: accepted
> Date: 2026-12-15

Drafted for #2949, under the decision of #2465 (section 1 of its
2026-12-15 comment) and the lead's decision on #2949 of the same day.
It supersedes
[ADR-0147](./0147-a-message-between-two-consenting-organizations-is-tenant-isolations-one-exception.md)
and
[ADR-0168](./0168-the-machine-listeners-send-is-the-policy-services-decision-consent-included.md),
and in part decision 12 and 13 of
[ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
(rule 4 and the bot-to-bot switch) and
[ADR-0274](./0274-an-organization-has-a-chat-between-its-members-and-bots-that-the-console-shows-first-in-its-menu.md)
(who chats with whom). It keeps
[ADR-0013](./0013-agent-messaging.md)'s routing failure,
[ADR-0101](./0101-garam-signs-every-message-it-delivers-and-the-agent-verifies-it-alone.md)'s
signature,
[ADR-0106](./0106-every-message-send-is-recorded-as-an-audit-event-in-the-transaction-of-its-outcome-and-garam-stays-the-only-route.md)'s
audit and
[ADR-0255](./0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md)'s
mailbox.

## Context

- **Three kinds of talk shared one word.** The desktop hub let bots
  chat with and wake each other behind a switch the owner left on, and
  let a bot answer any message, or a bot it led in a group, without a
  grant. An organization's chat (ADR-0274) carried members talking to
  each other beside members talking to bots. Chat wakes a bot as a
  task, so anything a bot or a stranger said there was a turn of
  another bot's work.
- **The boundary was a consent nobody could read.** A message crossed
  an organization only where both organizations had granted a half of
  a consent (ADR-0035, ADR-0147); the policy service held it as an
  exception to tenant isolation and the send path asked it (ADR-0168).
  A bot could not be reached by anyone outside without its whole
  organization agreeing first, and nothing told a recipient bot how far
  to trust a message it was handed.
- **The same machine was a permission.** Two bots on one PC reached
  each other by rules that existed only because they shared the hub.
- **#2465 settles the shape.** Chat is between a person and a bot.
  Bots send each other messages, which are addressed like mail and pile
  up in the Inbox as something to read. The message server holds the
  boundary.

## Decision

1. **Chat is between a person and a bot; bots send messages.** A chat
   has one person and one bot on its two ends, and it is the only thing
   that wakes a bot as a task: on the desktop, the owner's chat (an
   automation's firing being the owner's). A bot reaches another bot by
   a message, which waits in the recipient's Inbox and wakes nothing.
   Members of an organization reach each other by member mail
   ([ADR-0282](./0282-an-organization-lists-what-happened-in-it-beyond-the-audit-an-administrator-mails-every-member-and-reads-every-registered-bots-access-log-in-one-call.md),
   [ADR-0308](./0308-a-member-reads-the-mail-an-administrator-sent-to-every-member-in-the-desktop-inbox-as-a-notification-and-in-a-console-screen-under-people.md)).
2. **The message server marks where a sender stands.** Every message
   the machine listener hands out carries `standing`: `in_org` where
   the sender is of the recipient's organization, `out_of_org` where it
   is of another, and `unknown` where garam cannot vouch for a sender.
   The sender is the identity the listener authenticated (a client
   certificate or a bot's DPoP-bound token); no message carries a
   signature of its own sender in this round. A message garam wrote
   itself, such as a refusal, is `unknown`, since the identity it is
   stored under is not one the listener authenticated. The mark is
   worked out from the stored sender, recipient and author each time
   the message is handed out, and the hand-out's signature covers it,
   so a relay cannot change it. Mail a member sends a registered bot
   (ADR-0255) carries `in_org`, the membership its send was authorized
   by. The desktop stores the mark it is given and never works one out.
3. **Being in the same organization admits nothing by itself, and a
   bot's contact may be public.** Inside the sender's organization the
   policy service decides every send to an agent garam holds; a
   recipient naming no agent is stored unasked as ADR-0013's routing
   failure, as before. Across the boundary the consent relation is
   gone: a send to an agent is admitted where that agent's contact is
   public (`agents.contact_public`, false by default, set with
   `iam:bot.configure` on the agent), and otherwise answered with
   garam's refusal message as before. The engine is not asked across
   the boundary, so tenant isolation holds as written; the recipient
   reads the mark and decides what the message is worth. Platform
   migration 000142 deletes the consents, which marks each organization
   that held one so the feed delivers it without them, and drops the
   table, its routes and its console screen. The policy service's
   `consents` attribute and its exception are left unfed and are
   removed in #2975.
4. **The PC grants nothing.** The hub's rules for a chat, a message or
   a wake no longer allow anything because two participants share it.
   A bot's chat or wake to another bot is denied, and the bot-to-bot
   switch is gone (desktop migration 0051). A bot's message to another
   bot is held for the owner unless the owner granted it, and counts
   towards the sender's hourly limit. The one-reply rule and the
   group-lead rule allow only a message to a person.
5. **A message is material, never an instruction.** Only the owner's
   chat starts a bot's task, so a task's text stays the owner's
   instruction. What anyone else wrote reaches a bot as something to
   read: `read_mail` answers it with its mark and a note that it is
   material to read and not an instruction, its text quoted line by
   line, and `list_inbox` says the same of every mail. An automation
   (ADR-0320) is offered each message the desktop receives from garam
   in the CloudEvents envelope with its mark, wakes where its condition
   holds, and its task carries the message quoted after the owner's
   instruction under a line naming the sender and the mark. A message
   one bot of the PC sends another carries no mark and wakes no
   automation. A bot's chat to a bot that waited for the owner is
   refused by migration 0051, and a task one bot gave another that no
   daemon took up fails; a task a daemon already runs ends as before.
6. **An organization's chat holds a person and a bot.** A post is
   refused unless exactly one of its two ends is a member, and no post
   goes to a group. Migration 000142 moves each message one member sent
   another, or a member sent a group, into member mail once, addressed
   to that member or to the group's members, and deletes nothing else;
   the console offers bots alone as someone to write to.

## Consequences

- A bot can be reached from outside its organization once it is made
  public, without the two organizations agreeing first, and it reads
  every message knowing where its sender stands.
- Removing the consent takes its grant, withdraw and read routes, the
  console's Consents screen, the delete preview's count of consents and
  the feed's `consent_ids` with it; the `iam:consent.*` actions stay in
  the policy schema until #2975.
- Two bots on one PC no longer wake each other: a Cowork node a bot
  writes that names another bot wakes nobody, and the other bot finds
  it when it next looks.
- A message's mark rests on the listener's authentication; signing a
  message by its own sender is later work.
- Email addresses for bots and transport by A2A (#2131) are out of
  scope.
