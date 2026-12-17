# ADR 0281: A bot asks the owner a choice, and the Inbox shows it with the answers retry, leave it and reply in chat

> Status: accepted; completes ADR-0264
> Date: 2026-12-13

Drafted for #2826. The number is the one reserved for this work. #2827,
the owner asking a bot about a document, was drafted with it and is not
in it: the Documents screen it belonged to went with
[ADR-0300](./0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md),
and #2827 stays open to be asked again for a Cowork page.

## Context

- **What the owner decided** (mockup 8, #2460 comments 7655977994 and
  7656061235): the Inbox is the You space's alone, and what needs the
  owner stands in it among the mail.
- **What ADR-0264 left out.** The core had no record of a choice a bot
  asks the owner, so the Inbox showed grant requests and held mails and
  nothing a bot asked in its own words (decision 7 of ADR-0264).
- **What the core held.** A grant request is the owner's answer to one
  thing: a tool, a secret or a site a bot lacks. A bot that is stuck for
  another reason, a task that failed twice or a question only the owner
  can answer, had to send a chat, which wakes nobody and waits among the
  mail.

## Decision

1. **An ask is a record of the core.** It holds the bot, the question
   (1 to 1000 characters), the choices the bot offers, the task the bot
   had in hand when it asked, and whether the owner answered, with the
   choice taken and when (`owner_asks`, migration 0048). It is kept by
   `message.Service.AskOwner`, listed open by `Asks` and answered by
   `AnswerAsk`; `MessageService` binds `OwnerAsks` and `AnswerOwnerAsk`.
2. **The choices are a closed set the core can do:** `retry`, `leave`
   and `reply`. A bot names which it offers, and `leave` and `reply` where
   it names none. `retry` is offered only to a bot with a task in hand,
   since there is a task to run again; an ask that names a choice outside
   the set, or a retry with no task, is refused with `ErrChoice`.
3. **Answering does what the choice says.** `retry` gives the bot the
   task's text again as the owner's chat, which the chat path makes a
   new task, checked and traced as any chat of the owner's, and only for
   a task the owner wrote: a task from another bot or a mail is not run
   again under the owner's name, so the bot is not offered `retry` for
   it. The ask is closed before the task is given and opened again if
   the send fails, so a retry that was sent is never sent twice; `leave`
   closes the ask and does nothing; `reply` closes the ask, and the
   page opens the chat with the bot. An ask is answered once, a choice
   it does not offer is refused, and a retry that cannot be sent leaves
   the ask open.
4. **A bot asks with `ask_owner`,** a tool of the hub with the question
   and the choices. It does not wake the bot, and a bot the hub serves
   the messaging tools alone (a registered bot) is not served it: that
   list is the boundary of ADR-0258 and it is not widened here.
5. **A bot has one open ask.** A newer ask withdraws the bot's older open
   one, so a bot that asks each turn does not pile up rows. An ask is not
   closed when its task ends: it is the owner's to answer or leave, and a
   late Retry only runs the task if it is still the one the bot has in
   hand and the owner wrote it.
6. **The Inbox shows an ask as a row that needs the owner,** with the
   bot's avatar, its question and the time, in the mailbox of the owner
   alone. Opened, it shows the question and a button for each choice, the
   first as the main one. `reply` opens the Chat screen on the bot's
   chat. A failed answer says why and keeps the ask.

## Consequences

- A bot has one way to stop and wait for the owner that is not a grant
  or a mail, and the owner has one place to see it.
- The set of choices is the core's: a new choice is a change to the core
  and to the screen, not a word a bot writes.
- A bot's ask is read and answered by the owner alone: another bot's
  mailbox shows none.
- The owner is not told of an ask by a notification; the Inbox reads
  the core again every 2 seconds.

## Declined

- **Choices a bot words itself.** A label of a bot's own would need the
  core to know what answering it does, or to hand the label back to the
  bot as a chat; the three that are decided cover what #2826 asked for.
- **Asking from a failed task automatically.** A task fails for many
  reasons and the owner would be asked for each; a bot asks when it
  judges the owner can help.
