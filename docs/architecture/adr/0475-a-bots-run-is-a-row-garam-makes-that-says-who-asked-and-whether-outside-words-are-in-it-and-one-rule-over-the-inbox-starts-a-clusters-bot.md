# ADR 0475: A bot's run is a row garam makes that says who asked and whether outside words are in it, and one rule over the Inbox starts a cluster's bot

> Status: accepted, not built; garam-server's part of garam's ADR-0481;
> amends
> [ADR-0360](./0360-a-message-a-person-posts-to-a-cluster-bot-is-a-chat-turn-its-process-polls-apart-from-its-mailbox-and-its-answer-returns-to-the-conversation.md)
> (`pollBotChat` hands out more than a person's message),
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decision 12: a message to a bot has a row) and
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
> (decision 17: what names who asked is the run, and it reaches every
> operation)
> Date: 2026-12-31

garam's ADR-0481 says which work starts a bot of an organization, with
which tools, for whom, who turns it on and what stops it. This record is
how garam-server keeps a run and its mark, finds who asked, starts a
cluster's bot from the Inbox, and keeps its automations and waits.

## Contents
- Context
- Decision
- The order of the work
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

Read at `e1941b5632845bdf37123ff669691d702a91b8d9`.

- **A bot's request says which bot and which place, and not which
  work.** Nothing at garam can tell who asked, or what the bot read
  before.
- **A cluster's bot is handed a person's chat turn** by the long poll
  its process opens (ADR-0360), with a claim, a lease, three attempts, a
  stop (ADR-0418) and a check of the sender at each hand-out (ADR-0364).
- **What happens in a task or a page will be a row of the Inbox** for
  each reader, a bot among them (ADR-0467 decision 12).
- **garam-server has no automation.**

## Decision

### A run

1. **`bot_runs` has a row for each piece of work a bot is at.** It
   holds the ID, an opaque UUID; the organization and the bot; the kind
   (`chat`, `given`, `automation`, `wait`, or `owner`, a turn of a
   registered bot's own owner); what it is on, a turn, a task or a
   thread of a page; whether outside words are in it; its depth; when it
   began, was told to stop and ended, and how. It holds no word.
   - `bot_run_askers` has who asked, up to 20, written as the run is
     made and never by a request of the bot's.
   - `bot_run_rows` names the Inbox rows a run was started for. **A row
     stands there once at the most**, so what waits is the rows that
     stand in none, and there is no second list of it.
   - A run is deleted 90 days after it ended. What it made keeps what it
     needs of it (decision 5).
2. **garam makes the ID.** For a cluster's bot that is as it hands the
   work out. For a registered bot it is `beginBotRun`, which the desktop
   calls with its session for one of its owner's bots.
   - `beginBotRun` says `owner`, or names Inbox rows of that bot. garam
     reads who asked, the mark and the depth itself, applies decision
     9's checks but for the switch, which is the PC's, and refuses or
     answers the ID.
   - The desktop may say that outside words are in it. It cannot say
     that they are not where garam finds them.
   - A run of a PC that is not renewed for two minutes is ended.
     `renewBotRun` and `endBotRun` take the same session.
3. **The run stands in the claim `bot_run`**, first in the assertion the
   hub or the connector signs, then in the token garam signs from it.
   - The exchange reads the row: it is that bot's, of that place, and
     has not ended. Else it is refused with `bot.run_over`, and no token
     without the claim is given in its place.
   - **Every request reads the row again**, in the function that reads
     the caller, and is refused alike. A token opens nothing after its
     run.
   - An errand's `errand` and `run` stay as they are. A token with both
     is refused.
   - An assertion with no run is answered a token with none, so an
     earlier connector and desktop go on. Such a request is asked about
     as before, is refused where ADR-0473 asks who asked, and what it
     writes bears the mark.

### The mark

4. **Whatever can start or be read by a bot says whether outside words
   are in it**: `tasks`, `task_comments`, `task_questions`,
   `task_answers`, `messages`, `registered_bot_mail`, the mail of teams,
   a page, its comments and a bot's memory, each in a column of its own
   beside the sealed words.
   - It is `yes`, `no` or not known, and **not known is read as yes**. A
     person's own write is `no`. A write by a run takes the run's. A
     write by a bot's token that names no run is `yes`.
   - What was there before is not known, but for what people alone
     wrote, which is `no`.
   - **It only rises.** A trigger refuses an update that lowers it. A
     copy, a move and a version carry it on.
   - What a service brings in from outside is written as `yes` by that
     service, and a test goes through each way in.
5. **A run that is answered marked words is marked, before it is
   answered.** The read and the mark are one transaction, and the answer
   goes out after it commits. A write takes the run's row under a share
   lock and reads the mark under it, so no write slips in between.
   - A list and a search of a `given`, `automation` or `wait` run leave
     out what is marked and say how many were. Read by its own name, it
     is given, and marks the run.
   - Each operation says in one table what it does: gives words of
     somebody's, writes, or neither. A test fails for an operation that
     takes a bot's token and is not in it.
   - A task, a comment and a message a run makes keep the askers of the
     run and its depth, as ADR-0473 decision 17 has `asked_for`. So they
     are there after the run is gone.

### Who asked, everywhere

6. **`partiesOf` answers the owner, the bot and each of the run's
   askers, for every operation that takes a bot's token.** It is
   ADR-0473 decision 17's function, and this record takes away that only
   managing routes call it.
   - For a `chat` run the askers bound what manages the organization, as
     that decision has it, and nothing else. For `given`, `automation`
     and `wait` they bound every operation. For `owner` there are none
     beside the owner.
   - A bot among them is asked as itself with its own owner.
   - A list is asked for each. What one may not read is left out, and a
     single thing is answered as not there.
   - Each must be active in the organization at the request. A run with
     none it can name is refused everything.
   - A test calls each operation with an asker who may not, and fails
     where it is answered.
7. **Who asked is read from the rows the work is of**, by garam's
   ADR-0481 decision 8:
   - of a task, `asked_for` and the writers of `task_changes` since the
     version last confirmed;
   - of a comment, its writer; of a message of a bot, that bot and the
     askers it was sent with;
   - of the end of a task the bot gave, that task's own `asked_for` and
     whoever answered or finished it since.

   More than 20, or a writer not known, starts nothing, and the task
   shows that it waits to be confirmed.

### What starts a cluster's bot

8. **One function, `startable`, reads the Inbox rows of a bot that stand
   in no run, and is all that starts given work.** It takes the kinds of
   garam's ADR-0481 decision 2 whose mark is `no` and whose writer is of
   the organization. No route and no service calls the bot by another
   way.
   - Rows on one thing are one start. They go to the conversation that
     thing has with the bot, by a name garam draws, as a chat's is
     (ADR-0403).
   - **A bot's mailbox starts nothing.** A message to a bot writes a row
     of the Inbox in its transaction, and that row starts or does not.
     The bot reads its messages by the tool that lists its mail:
     `listRegisteredBotMail` answers those of the mailbox too, and
     taking one completes it. A mail to a bot has a row likewise.
   - A row from before this is deployed stands as handed out and starts
     nothing.
9. **`pollBotChat` hands it out.** A turn has `kind` and `run`, and for
   `given` its body is garam's one line: what kinds of things came, how
   many, and on what, by its ID. It has no title, no name and no word of
   anybody's.
   - **It is handed only to a process that says it takes it**, by a
     parameter of the poll. To any other nothing changes.
   - A person's turn goes before given work, and that before an
     automation. The claim, the lease and the three attempts are
     ADR-0360's.
   - At each hand-out garam asks again, in this order: the
     organization's switch, the bot's, the askers (decision 7),
     `iam:bot.chat` on the bot of each person among them and
     `iam:message.send` of each bot, the depth, the limits. What does
     not pass stays where it is. The first of these that held it is
     shown to who asked, with no more than that.
   - After three attempts its rows are set aside, and who asked is told.
   - What the bot says at the end is posted into no conversation. It is
     kept sealed as the work's last words (ADR-0418), for who asked to
     read, and goes as that work's output does.
10. **The limits are counted from `bot_runs`**, under a lock on the bot,
    in the transaction that makes the run. So every replica shares them
    and a restart forgets none.
    - The values are garam's ADR-0481 decision 16's, in one group of
      `serve`'s settings, checked as it starts. No route answers or
      changes them.
    - The depth is the greatest of its rows' and one more, and nought
      where a person's act is among them.

### Switches and stops

11. **`bot_work_settings` has a row for a bot**: whether given work
    starts it, by whom that was set and when. No row is on. For a bot
    whose declaration says that it runs on a subscription, no row is
    off.
    - `updateBotWork` takes a session alone and asks
      `iam:bot.configure` on the bot. A bot's token is refused, a
      registered one's too.
    - The organization's switch is a column of the organization's
      settings, changed by a session with `iam:org.update`.
    - Each is written with a row of `org_changes`.
    - Turned off, it tells each run it covers to stop, by ADR-0418's
      request, and a run told to stop 30 seconds ago is ended, whatever
      its process does.
12. **Who may give work is the rule on `iam:bot.chat` and nothing
    else.** `getBotWork` answers whether everybody may or who, read from
    the one guardrail the screen writes, and says where another rule
    bears on it. `updateBotWork` with a choice of people and teams
    writes that guardrail through the policy service as the presser, by
    ADR-0473 decisions 4 to 6. It is stored nowhere else.
    - An answer rests on it at each hand-out and each chat, so a change
      holds for what waits already.

### Automations and waits

13. **`bot_automations` has the automations of clusters' bots**: the
    bot, who made it and who changed its words, the schedule, whether it
    is on, the instruction sealed under the organization's space key by
    a key of its own, the tools it allows, when it is due and when it
    last ran.
    - Its operations take a session or that bot's token. A bot makes one
      for who asked it, and only in a run that has no mark. It asks
      `iam:bot.chat` of each asker. At most 20 for one person and bot,
      and no oftener than every five minutes.
    - `serve machine` looks each ten seconds, under an advisory lock,
      and writes **a chat turn of who made it** with a run of the kind
      `automation`. `bot_chat_turns.message_id` stays required: the turn
      is of a message in that person's conversation with the bot, which
      the server writes as the automation's.
    - One that is due while its last turn waits is not written twice.
    - Where its maker left, is suspended or may not chat with the bot it
      is turned off in the same transaction, with the reason.
    - It goes with the bot, and with its maker's account.
14. **A wait is a row of the same table with one time and no schedule**,
    made by the bot in a run, for that run's conversation and with its
    askers and its mark. At its time it is one start of the kind `wait`.
    30 a bot, 7 days ahead and 30 at most.

## The order of the work

| | What | After |
|---|---|---|
| 1 | A message of the mailbox is listed and taken by the tool (8) | nothing |
| 2 | `bot_runs`, the claim, the reading of a caller (1 to 3) | garam's contract |
| 3 | the mark (4, 5) | 2 |
| 4 | who asked at every operation (6, 7) | 2, ADR-0473 step 8's `manager` |
| 5 | the rule, the hand-out, the limits, the switches and the stops, in one change (8 to 12) | 3, the Inbox's rows of ADR-0467 |
| 6 | automations and waits (13, 14) | 2, 3 |

5 is turned on for no organization before 3 and 4 are deployed and the
bots' processes and connectors that name their runs are there. A
security review reads 2 to 5 together.

## Rejected alternatives

- **A queue of wakes beside the Inbox.** It would say again what a row
  says, and one of the two would be wrong after a failure. The rows that
  stand in no run are the queue.
- **A cursor for each bot over the Inbox.** A row whose transaction
  ended late would be passed over.
- **The run named in a header by the bot's tools.** The bot would choose
  whose rights it works with.
- **Asking of who asked only as the work starts.** Somebody suspended
  meanwhile would go on through the bot.
- **The turn or the task in the token, as ADR-0473 decision 17 had it.**
  It cannot say which of two starts on one task a request is from, has
  no place for a PC's work, and says nothing of the mark.
- **A mark in the sealed words.** garam could not leave it out of a list
  without opening each.
- **The limits in the connector's memory.** A restart begins the hour
  anew, and two replicas have two.
- **Turning the mailbox into turns.** What another bot writes would
  stand where a person's instruction stands (ADR-0360).
- **A list of who may give work beside the policies.** Two answers to
  one question, of which a screen would show one.

## Consequences

- A request of a bot costs a read of its run, and for given work a
  question for each asker, up to 20, sent in one call.
- What a cluster of an earlier release writes bears the mark, so it
  starts no other bot until that cluster is upgraded.
- A message to a bot that nobody asks to work and whose switch is off is
  read when the bot next works, and goes after 30 days as before.
- A page that many edit, a bot of an earlier release among them, bears
  the mark for good.
- An organization that wants an automation of a member who leaves makes
  it anew.

## Signs the decision was wrong

- Given work waits for want of a known asker, often.
- Most pages of an organization come to bear the mark, and runs find
  nothing.
- The reads of runs or the questions for askers show in the time of a
  request.
- A bot is started twice for one row.
