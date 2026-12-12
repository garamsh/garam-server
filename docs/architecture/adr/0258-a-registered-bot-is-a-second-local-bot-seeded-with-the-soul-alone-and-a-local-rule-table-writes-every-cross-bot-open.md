# ADR 0258: A registered bot is a second local bot seeded with the SOUL alone, and a local rule table writes every cross-bot open

> Status: accepted
> Date: 2026-12-13

Built for #2776 and #2781. Carries out, on the desktop, decisions 1 to 4
of
[ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md)
and decisions 9 to 12 of
[ADR-0255](./0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md),
which fixed what garam holds and left what the desktop does to this
change. The decision is the owner's in
[#2481](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498)
and its
[addition](https://github.com/garamsh/garam/issues/2481#issuecomment-7654670161).
It narrows
[ADR-0225](./0225-a-pc-joins-an-organization-as-a-record-of-its-hub-and-shows-it-one-representative-bot.md)
decision on the default representative.

## Context

- After ADR-0225 a joined organization was shown one of the owner's own
  bots: the one the owner chose, or else the first assistant, or else
  the first bot. A bot nobody chose was therefore shown to an
  organization, with the owner's inbox behind it.
- ADR-0251 hands an organization a SOUL by a handshake, and ADR-0255
  gives the registered bot a credential and routes of its own. Nothing
  on the desktop yet made the bot that credential belongs to, carried
  its mail or wrote who opened it.
- The hub opens a bot's chat and mailbox to whoever asks. With a second
  principal on the PC, that has to be a rule rather than a habit.

## Decision

1. **Accepting a registration makes a second local bot, seeded with the
   SOUL and nothing else.** It has a name, a SOUL, no memory, no
   documents, no secrets, no connectors and none of the owner's bots'
   files. The owner's bot is read and written by nothing in the
   handshake. The bot is made first and the credential is issued last,
   so a failure leaves no credential for a bot that does not exist.
2. **The credential is kept in the OS keyring under
   `registered-bot/<id>`**, never in SQLite, never in a log. The
   carrier presents it to the mail and access routes and uses the
   owner's session for the handshake alone.
3. **The carrier moves mail between garam and the bot's inbox.** Each
   30 seconds it lists, takes and delivers what garam holds for the
   bot, as the correspondent participant `org:<org>` (who stands for the
   organization's members and is neither the owner nor a bot), and
   carries the bot's reply back with `replyTo`. A message is carried
   once: `registered_bot_mail` keeps its remote identifier unique per
   registration and direction.
4. **No default representative.** Joining an organization shows it no
   bot. A representative exists only where the owner chose one, and a
   registered bot is never one. This narrows ADR-0225, whose default
   showed the owner's first bot.
5. **One local rule table, for three subjects.** The subject is the
   owner, a personal bot or a registered bot. The owner and a personal
   bot may open a bot's chat or mailbox; a registered bot opens its own
   and no other, the owner's included. The table is one function of
   `(subject, action, target, own)`, and a refusal is a typed error,
   not an empty list.
6. **Every open of another bot is written locally, and told to the
   organization from a queue of its own.** `bot_access` keeps one row
   for each open: who opened what of which bot and when. What is told
   merges the opens by the same actor of the same target inside five
   minutes into one entry, so reading a thread is not hundreds of
   lines, but nothing is merged away locally. Each registered bot,
   that is each organization, has its own queue. An entry garam.sh did
   not take stays waiting and is retried with a persisted backoff, 30
   seconds doubling to one hour; it is never dropped by age. One
   organization failing holds back no other, a send that never answers
   included: each bot's queue has its own lock and a send ends after 20
   seconds, and an open never waits for a pass already under way. A
   queue holds 1000 waiting entries; past that a repeated open (the same
   actor and target within five minutes of a waiting entry) is counted
   into that entry (`opens`) and one that is no repeat is still written,
   so nothing is dropped and the table grows only with distinct opens.
   A queue that keeps failing, or is full, is shown on the page as a
   banner naming the organization and the bot (how many sends failed,
   why), from the bot's access status, and not only in the log. An
   entry whose registration ended is left in the record and no longer
   sent.
7. **A personal bot's open of a registered bot's mailbox is shown to the
   owner on screen** as a notice, unless the owner
   already shows that organization that bot. The owner's own opens are
   not a notice.
8. **Ending a registration removes the bot; it never becomes a personal
   bot.** An ended bot is in no row of the table, so it opens nothing
   and a standing the hub cannot read refuses too (the table fails
   closed). On an end, by the owner or by the organization, the state
   goes to ended first, then the bot is untagged, its credential
   deleted (a registration with no credential issued is no error), the
   Bot stopped and removed from the daemon, and the owner told on
   screen that what it built belongs to the organization. A step that
   failed is repeated by the next sync, and the owner is told when the
   removal finishes, once. The participant row stays as history, and so
   do its chats and mail and the SOUL the registration kept: they are
   the owner's local record of what the bot did, and nothing of them is
   shown to the organization again; the owner can delete them as any
   chat.
9. **A change in how a registered bot is isolated is told to the
   organization.** The registration keeps the isolation the
   organization was last told, and a sync that finds the bot's
   workspace kind reads otherwise sends it with the owner's session
   (#2800). A desktop is always `member_pc`, so where it runs never
   changes.
10. **The table has two targets, the mailbox and the chat.** A workspace
    target is dropped, as the host sandbox and the daemon refuse a
    workspace read (ADR-0253) and the desktop has no path for one. The
    document, connector and secret entries, and those of products and
    orders, are not in the table either: they act by the calling bot,
    and a registered bot is served the messaging tools alone (send chat,
    send mail, list and read its inbox), so each is refused for it and
    none is listed to it. The restriction is a required argument of
    `bottool.NewService`, so no hub is built without it, and a bot whose
    standing cannot be read is restricted. `list_participants` is not
    served: the names and roles are the owner's. A test covers each
    entry. A rule for a case the hub does not serve would be a table
    that tests nothing.

## Consequences

- An organization is shown no bot of the owner unless the owner says so,
  and the one it is shown is a copy of a SOUL that holds nothing else.
- The owner reads who opened a registered bot, and so does the
  organization, so the arrangement is checkable from both ends.
- A registered bot that is ended loses its credential at once and is
  removed from this PC; the entries it wrote stay with the owner.
- The carrier polls. Mail waits up to 30 seconds, and a PC that is off
  receives it when it is on again.
- Every message read now passes the table, so a new way to read a chat
  or a mailbox has to go through it. The scenario test that opens each
  route is the check.

## Signs the decision was wrong

- Owners ask for the representative to be chosen for them, or an
  organization asks for one it never received.
- The five-minute merge of what is told hides an open a reader meant to
  see, or the record grows so that the trace is not read.
- A registered bot needs the owner's files to be useful, and owners
  copy them in by hand, which is the leak the SOUL-only rule exists to
  stop.
- Unsent entries pile up in `bot_access` because the route refuses them
  for a reason the desktop does not see.
