# ADR 0500: An automation of a cluster's bot is one sealed row that the bot makes off and its maker turns on in the press of its card

> Status: accepted, built in part: none starts at its time yet
> Date: 2027-01-02

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

garam's side of garam ADR-0481 decision 13 and
[ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
decision 13.

## Context

- The contract has five operations over automations, which are a
  person's own with a bot, and a card on which that person turns on what
  the bot made.
- A bot that writes what itself does later could be told to by words
  from outside, and an administrator could read what a member has a bot
  do.

## Decision

1. **One row of `bot_automations` is one automation.** Its instruction
   and what it may use are one sealed value under a key of the row
   (`seal.Words`), bound to the row, its bot and its maker, which the
   database never changes. The schedule is in columns, since the time it
   is due is found by it.
2. **Its words are opened for its maker alone.** Who may configure the
   bot is answered the row without them, and the store opens none. They
   turn one off or delete it, and that is a line of `org_changes`. What a
   maker does of their own is none, as their chat is not.
3. **A bot reaches them at a chat turn that one person wrote with no
   outside words in it.** The write reads that again of the run, which it
   holds, so what comes into the run waits for it.
4. **What a bot made or changed is off and names the run.** The card
   keeps the automation's ID and version in what its revision covers, and
   is drawn by the version there is now. The press turns the automation
   on, or deletes one made in that run, in the transaction that keeps the
   answer.
5. **The next time is kept in the row.** An interval keeps its beat from
   when it was turned on. A time of day is the clock's of the named zone:
   one that the clock says twice is the first, and one that it skips is
   as long after the change as it was after the time before.
6. **It is not in the file of an organization's data**, as a person's
   chats with bots are not.

## Alternatives rejected

- **Sealing the schedule with the words.** Each look for what is due
  would open every row.
- **The automation's words on the card.** They would be kept twice, and
  the card's would be those of before a change.
- **Keeping the run's check in the handler alone.** Outside words that
  come in between are then in what is written.

## Consequences

- `createBotAutomation` with `email` answers `automation.trigger` until
  automations on new email are built.
- A row whose words no longer open is listed without them, and deleted.
