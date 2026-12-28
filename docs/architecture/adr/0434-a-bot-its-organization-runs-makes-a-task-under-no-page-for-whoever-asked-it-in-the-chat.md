# ADR 0434: A bot its organization runs makes a task under no page for whoever asked it in the chat

> Status: accepted, built; supersedes in part ADR-0381 decision 6;
> decisions 1, 3 and 4 superseded in part by
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (a task has no page to manage; not built)
> Date: 2026-12-27

## Context

ADR-0381 decision 6 gives a task under no page to its maker to manage,
a bot's owner in the place of a bot, and refuses one by a bot its
organization runs, which no person owns. A person who asks such a bot in
the chat for a task names no page, so the request always fails, though
one person asked for it.

garam-server holds that person: a chat turn is a person's message the
bot has taken and not answered. The request that makes the task carries
no turn, and a name it carried would be the caller's word.

## Decision

1. **Whoever asked stands in for the owner.** Where a bot its
   organization runs makes a task under no page, the person whose chat
   turns it holds in that organization manages the page. The bot and the
   assignee edit it, and an assigned bot's owner does, as ADR-0381
   decision 6 has it. Nobody else reaches it. The bot is its author, and
   `requested_by` is the person.
2. **The person is read from the turns and never from the request.** A
   turn counts once it is handed out, while it is neither answered, ended
   nor stopped. A message that waits to be taken is no turn. The lease of
   the hand-out is not asked, as no report or reply asks it: nothing
   renews it while the bot works. A card's turn is found by the same
   rule. A turn a dead process left counts until the bot polls, which
   hands it out again, one turn still, or ends it.
3. **Exactly one person.** With no such turn the request is refused with
   `cowork.no_manager`, as before. With turns of two people or more
   nobody is chosen and it is refused with `cowork.many_askers`.
4. **Both are asked for.** The bot needs what it needed to make a task.
   The person is an active member who holds `document.write` on the
   organization, which making the page themselves would ask, and is
   refused with `cowork.asker` otherwise. That they are active is read
   again where the page is written.

## Rejected alternatives

- **The person as an argument of the request or of the tool.** The
  caller would choose who manages the page.
- **The latest sender of several.** One person's request could land on
  another's page.
- **The bot as the manager.** A bot manages nothing (ADR-0381
  decision 7).

## Consequences

- A member whose role holds `document.read` alone, with no permit for
  `document.write`, gets no task this way.
- The server cannot tell which of the bot's works sent the request. A
  task made by other work, a mailbox's or an automation's, while one
  person's chat turn is held is taken as that person's. It reaches that
  person, the bot and the assignee alone.

## Signs the decision was wrong

- Tasks appear for people who did not ask for them.
- Members are refused often enough that a bot's task needs a place of
  its own for them.
