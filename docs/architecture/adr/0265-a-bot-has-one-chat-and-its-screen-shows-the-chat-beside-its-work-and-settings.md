# ADR 0265: A bot has one chat, and its screen shows the chat beside its work and its settings

> Status: accepted; decision 4 superseded in part by [ADR-0302](./0302-the-work-tab-lists-the-items-of-a-bots-workers-and-subagents-as-the-daemon-reports-them.md)
> Date: 2026-12-13

Drafted for #2807. It supersedes ADR-0230. 0262 is taken on `dev` by
#2822, and this is the next free number.

## Context

- **What the owner decided** (#2465, #2460 comments 7655977994 and
  7656061235, mockup 8). A bot has one chat. The Bots screen is the chat
  in the centre, and at the right, always open, two tabs: Work, and
  Settings.
- **What was built.** ADR-0230 gave a bot a default conversation and
  topic conversations, each a thread of the owner's chat with its own
  messages, hand-off and task input. The screen had tabs for a bot's
  overview, instructions, connectors and automations.
- **What the core already holds.** The task in hand and the finished
  ones of a bot (`Bot.activity`), the steps a task took
  (`conversationEvents`: tool use, answers and worker starts), the
  automations with their next run, the memory index and the deletion
  that waits for the task (`DeleteAfterTask`).

## Decision

1. **A bot has one chat with the owner.** Topic conversations are
   removed end to end: the hub keeps no thread, `send` and the task
   input name none, and a bot's `send_chat` answers the one chat.
   ADR-0230 is superseded.
2. **Migration 0039 folds the topics already kept into the one chat.**
   The messages of every topic thread keep their time and order, move to
   the bot's chat, and the thread rows and the thread column are
   dropped. A task that carried a topic's title loses it; its summary
   stays.
3. **The Bots screen is the chat in the centre, and two tabs at the right
   in a panel 320 pixels wide that is always open.** The header holds
   the bot's name and state and one button, Pause, Resume or Don't
   pause.
4. **Work shows three sections.** In progress is the task in hand, which
   unfolds the steps it took since it started, as the core's events
   carry them (the tool uses and answers of the bot and of the bots it
   asked). Up next is the tasks that wait in the hub for the bot
   (`MessageService.Waiting`), then its automations that are on, by the
   time they fire next, worded Today, Tomorrow or by date. Done is the
   tasks finished, with their outcome, in words and not by colour alone.
   An item can be quoted into the chat's box, which takes focus. No step
   or task is invented: a section with nothing in it has no sentence.
   The daemon reports one task in hand for a bot and no subagents of
   it, so a worker's or subagent's own items are not listed; #2832
   asks the daemon for them.
5. **Settings is a list of sections that unfold:** instructions with the
   bot's look, memory, model, workspace, connectors and automations,
   who may reach it, and Restart and Delete. Each section holds the
   control the earlier tabs held; delete waits for the task in hand and
   says where the daemon is too old to wait.
6. **The right panel is 300 pixels wide** and is a tablist: the arrow
   keys, Home and End move between its tabs.
7. **A registered bot's screen is the same screen,** and the rule table
   holds as before (ADR-0258 decision 10): it is served the messaging
   tools alone, a refused tool is not traced, and so a step Work lists
   is one the table allowed.
8. **Every word is in the message catalogue, in English and Korean.**

## Consequences

- A person finds a bot's whole conversation in one place; a topic they
  opened is read in the chat, in order.
- The task input of a bot no longer carries a thread title or an
  earlier conversation's messages.
- The screen has no groups, no "Mine" filter, no register button and no
  star in the header: the shell of ADR-0261 decides the list, and the
  mockup's others have no data behind them yet.

## Signs the decision was wrong

- People ask to keep separate threads with one bot.
- The steps of a task are too many or too few to follow in the panel,
  which would mean the core's events are not the progress people mean.
