# ADR 0475: A bot's run is a row garam makes that says who asked and whether outside words are in it, and one rule over the Inbox starts a cluster's bot

> Status: accepted, built in part: the runs of a chat turn and of an
> owner's own (1 to 3), the mark of outside words but what one run
> hands the next (4, 5) and the start of a cluster's bot on what it was
> given (8 to 10, in part); garam-server's part of garam's ADR-0481;
> superseded in part by
> [ADR-0502](./0502-which-guardrail-says-who-may-give-a-bot-work-is-read-from-its-text.md)
> (decision 12: no GRN of the guardrail is kept); amends
> [ADR-0360](./0360-a-message-a-person-posts-to-a-cluster-bot-is-a-chat-turn-its-process-polls-apart-from-its-mailbox-and-its-answer-returns-to-the-conversation.md)
> (`pollBotChat` hands out more than a person's message),
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (decision 12: a message to a bot has a row) and
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
> (decision 17: what names who asked is the run, and it reaches every
> operation); decisions 5 and 8 amended by
> [ADR-0477](./0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
> (what a connected service answers is given and marks, and a person's
> confirmation starts a marked task that no restricted run wrote);
> decisions 8 and 9 amended by
> [ADR-0478](./0478-garams-slack-app-commits-a-signed-event-before-it-answers-links-a-member-by-slacks-own-sign-in-posts-through-the-one-function-of-calls-and-deletes-what-it-read.md)
> (a call from Slack starts a bot, and its run's last words are posted in
> the thread);
> decisions 1 and 7 amended by
> [ADR-0496](./0496-a-write-that-words-a-task-adds-its-writer-to-the-runs-on-it-in-the-writes-transaction-and-a-person-confirms-the-version-they-saw.md)
> (what is kept of who asked and of a confirmation)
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
- Errata

## Context

Read at `e1941b5632845bdf37123ff669691d702a91b8d9`.

- **A bot's token names the bot and its place.** This record adds the
  work.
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
   thread of a page; its conversation; whether outside words are in it;
   its depth; when it was handed out, began, was told to stop and ended,
   and how. It holds no word.
   - `bot_run_askers` has who asked, up to 20, and **only grows**, never
     by a request of the bot's. A write of a task's title, text, due
     time, links or answers, and a move that gives it, adds its writer
     to every run in hand on that task, in the write's transaction. A
     run that is answered another task's words has nobody added: those
     are material. Where it passes 20, or who is added may not start the
     bot, the run is told to stop and the task waits to be confirmed.
   - `bot_run_rows` names the Inbox rows a run was started for.
   - **An Inbox row of a bot has `started`**, set in the transaction that
     makes the run and taken back by nothing but an attempt that did not
     begin. What waits is the rows where it is not set, and there is no
     second list of it. It lives as long as the row, whatever becomes of
     the run. Every row there was as this is turned on for an
     organization is set.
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
     `renewBotRun` and `endBotRun` take the same session. A run begun in
     place of one that ended names it, and takes its askers, its mark
     and its depth.
   - `renewBotRun` can raise the mark. The hub gives the bot outside
     words, and lets it write, only once that is answered.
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
   - **It stands in a token for whatever audience**, and is part of that
     token's contract. A service registers that it sends the run with
     its question to the policy service. Until one has, no token for it
     is given to a `given`, `automation` or `wait` run. The policy
     service then asks each who asked, and refuses a run that ended.
   - An assertion with no run is answered a token with none, so an
     earlier connector and desktop go on. Such a request is asked about
     as before, is refused where ADR-0473 asks who asked, and what it
     writes bears the mark.
   - **An instance names runs from the first assertion its connector
     signed with one**, which garam records. From then on an assertion
     or a token of that instance without a run is refused with
     `bot.no_run`, but for the routes by which the bot's process polls,
     reports and replies. A desktop is held to the same from its first
     `beginBotRun`. A person who may configure the instance clears the
     record in the console to go back to an earlier connector, and that
     turns its given work, automations and waits off.

### The mark

4. **Whatever can start or be read by a bot says whether outside words
   are in it**: `tasks`, `task_comments`, `task_questions`,
   `task_answers`, `messages`, `registered_bot_mail`, the mail of teams,
   a page, its comments and a bot's memory, each in a column of its own
   beside the sealed words.
   - It is `yes`, `no` or not known, and **not known is read as yes**. A
     person's own write is `no`. A write by a run takes the run's. A
     write by a bot's token that names no run is `yes`.
   - Each column's default is not known, so a row that an earlier release
     wrote is not read as `no`.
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
   - **A `given`, `automation` or `wait` run is not given what is
     marked**, by a list, a search or its own name. A list says how many
     were left out. A single thing is refused with `bot.outside_words`,
     which says that it came from outside and waits, and that a chat
     with a person who wrote the turn may read it.
   - **The mark is the conversation's too.** A run that goes on in a
     conversation begins with the mark of every run before it there, and
     an automation's run with that of the chat it is written into. Only
     a turn a person wrote begins without it.
   - Each operation says in one table what it does: gives words of
     somebody's, writes, or neither. A test fails for an operation that
     takes a bot's token and is not in it.
   - **What an operation gives that has no column for the mark is
     marked**, and so is what another organization or nobody of this one
     wrote, whatever its column says. An operation is taken off this
     only by a line of that table that names why every word it gives is
     of this organization or garam's own.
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
     and `wait` they bound every operation. For `owner` the one who
     asked is the owner, and stands in `bot_run_askers`.
   - A bot among them is asked as itself with its own owner. Wherever a
     bot with an owner is among who asked, its owner is too.
   - **Three things are the bot's own and are asked of the bot and its
     owner alone**: the thing the run is on, with its comments and
     questions; the rows and messages the run was started for, and those
     of its conversation; and the bot's memory. No other message, Inbox
     row or task of the bot is given in such a run but as who asked may
     read it.
   - A list is asked for each. What one may not read is left out, and a
     single thing is answered as not there.
   - Each must be active in the organization at the request. A run with
     none it can name is refused everything.
   - A test calls each operation with an asker who may not, and fails
     where it is answered.
7. **Who asked is read from the rows the work is of**, by garam's
   ADR-0481 decision 8:
   - of a task, `asked_for` and the writers of `task_changes` since the
     version last confirmed, whoever gave it to the bot among them;
   - of a comment, its writer; of a message of a bot, that bot and the
     askers it was sent with;
   - of the end of a task the bot gave, that task's own `asked_for` and
     whoever answered since; who finished or returned it is asked for
     the right to start the bot and for nothing else;
   - of an automation its maker, and of a wait the askers of its run.

   More than 20, or a writer not known, starts nothing, and the task
   shows that it waits to be confirmed. Work behind which no person is
   found starts nothing.
   - **`confirmTask` confirms it.** It takes a session alone, of a party
     of the task, and names the version they saw. It is refused where
     the task changed since. Who confirms is who asked from then on, and
     the mark stays.

### What starts a cluster's bot

8. **One function, `startable`, reads the Inbox rows of a bot that have
   not started, and is all that starts given work.** It takes the kinds of
   garam's ADR-0481 decision 2 whose mark is `no` and whose writer is of
   the organization. No route and no service calls the bot by another
   way.
   - Rows on one thing whose askers are the same are one start. Rows with
     other askers are another.
   - **It goes on in an earlier conversation only where everybody who
     asks now was among who asked in every run of that conversation.**
     Otherwise it begins a new one on the same thing. garam draws the
     conversation's name, as a chat's is (ADR-0403), and keeps it on the
     run. A message of a bot goes to the conversation of the message it
     answers, by the same rule, and else begins one.
   - A row whose task has ended or went to somebody else, and a message
     that says it is status alone, is closed and starts nothing.
   - **A bot's mailbox starts nothing.** A message to a bot writes a row
     of the Inbox in its transaction, and that row starts or does not.
     The bot reads its messages by the tool that lists its mail:
     `listRegisteredBotMail` answers those of the mailbox too, and
     taking one completes it. A mail to a bot has a row likewise.
9. **`pollBotChat` hands it out.** A turn has `kind` and `run`, and for
   `given` its body is garam's one line: what kinds of things came, how
   many, and on what, by its ID. It has no title, no name and no word of
   anybody's.
   - **It is handed only to a process that says it takes it**, by a
     parameter of the poll. To any other nothing changes.
   - **It is handed only to a bot whose instance names its runs**
     (decision 3).
   - A person's turn goes before given work, and that before an
     automation. What waited over 30 minutes goes before whatever came
     after it. The claim and the lease are ADR-0360's.
   - **A run that began is not handed out again.** The process says that
     it began before it starts the engine. One handed out that did not
     begin before its lease ran out is handed out again, three times at
     the most. One that began and was cut off ends as `cut_off` and is
     shown so to who asked, and one of them starts it again by a
     session. Each attempt counts as a start.
   - **A run of these kinds lasts an hour at most**, and is then told to
     stop.
   - While one runs, the chat with the bot shows that it is at work and
     since when, on what to who may read it, and the stop to who may
     stop it. A chat turn that comes ends no run.
   - At each hand-out garam asks again, in this order: the
     organization's switch, the bot's, the askers (decision 7),
     `iam:bot.chat` on the bot of each person among them and
     `iam:message.send` of each bot, the depth, the limits. What does
     not pass stays where it is. The first of these that held it is
     shown to who asked, with no more than that.
   - After three attempts that did not begin, its rows are set aside,
     and who asked is told.
   - What the bot says at the end is posted into no conversation. It is
     kept sealed as the work's last words (ADR-0418), for who asked to
     read, and goes as that work's output does.
10. **The limits are counted from `bot_runs`**, under a lock on the bot,
    and, for the organization's, on the organization, in the transaction
    that makes the run. So every replica shares them and a restart
    forgets none.
    - A run counts once for each person in `bot_run_askers`, whichever
      bot it came through, and automations and waits count with the
      rest.
    - The values are garam's ADR-0481 decision 16's, in one group of
      `serve`'s settings, checked as it starts. No route answers or
      changes them.
    - The depth is the greatest of its rows' and one more, and nought
      where a person's act is among them.

### Switches and stops

11. **`bot_work_settings` has a row for a bot**: whether given work
    starts it, by whom that was set and when. No row is on. For a bot
    that runs on a subscription, by its declaration or by its
    connector's report, no row is off.
    - `updateBotWork` takes a session alone and asks
      `iam:bot.configure` on the bot. A bot's token is refused, a
      registered one's too.
    - A bot on a subscription is turned on by the person who signed in
      with it alone, and by nobody where garam does not know who that
      is. A change of how the bot reaches its model removes the row.
    - The organization's switch is a column of the organization's
      settings, changed by a session with `iam:org.edit`.
    - Each is written with a row of `org_changes`.
    - Turned off, it tells each run it covers to stop, by ADR-0418's
      request, and a run told to stop 30 seconds ago is ended, whatever
      its process does.
    - **The connector asks whether the run stands at each call of a
      company's connector or a secret**, holding an answer 10 seconds at
      most, and closes the run's way and ends its processes where it does
      not. An answer it cannot have is no.
    - A run one of whose askers left, was suspended or may no longer
      chat with the bot is told to stop, in that change's transaction
      where garam-server makes it, and else at its next request.
12. **Who may give work is the rule on `iam:bot.chat` and nothing
    else.** `getBotWork` answers whether everybody may or who, read from
    the one guardrail the screen writes, and says where another rule
    bears on it. `updateBotWork` with a choice of people and teams
    writes that guardrail through the policy service as the presser, by
    ADR-0473 decisions 4 to 6. The choice is stored nowhere else.
    - `bot_work_settings` keeps the GRN of that guardrail. One whose text
      is no longer the screen's form is answered as written by hand, and
      `updateBotWork` does not change it.
    - Only those chosen may. An owner or an administrator who is not
      chosen is refused as anybody.
    - `getBotWork` answers the rule and who is chosen to a caller with
      `iam:policy.read`. Any other is answered whether they themselves
      may.
    - An answer rests on it at each hand-out and each chat, so a change
      holds for what waits already.

### Automations and waits

13. **`bot_automations` has the automations of clusters' bots**: the
    bot, who made it, the schedule, whether it is on, the instruction
    sealed under the organization's space key by a key of its own, the
    tools it allows, when it is due and when it last ran.
    - **It is its maker's.** Its maker alone reads and changes its words,
      by a session, with `iam:bot.chat` on the bot. A caller with
      `iam:bot.configure` is answered that it is there, whose it is and
      when it runs, and may turn it off or delete it.
    - The bot makes, reads or changes one only in a `chat` run of a turn
      a person wrote, that bears no mark and whose one asker is its
      maker. What it made or changed is off until its maker presses the
      card that shows it (ADR-0432 of garam), with their session.
    - At most 20 for one person and bot, and no oftener than every five
      minutes.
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
    askers, its mark and its depth, one deeper. At its time it is one
    start of the kind `wait`, which begins with that mark: a wait that
    bears it is handed out, and what it sends starts no given work.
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
security review reads 2 to 5 together. `confirmTask` comes with 4.

**Going back past step 4** begins with the switch of every organization
on and every run of the three kinds ended, and the migration down
refuses while one is open. A turn an automation wrote is handed only to
a process that takes it.

## Rejected alternatives

- **A queue of wakes beside the Inbox.** It would say again what a row
  says, and one of the two would be wrong after a failure. The rows that
  have not started are the queue.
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
- **Limits counted by each program apart.** Several would each have
  their own.
- **What waits read from the rows that stand in no run.** A run is
  deleted before its rows are, and its work would start again.
- **A claim lengthened while given work runs, and three attempts for it.**
  What it sent to another company goes again with each.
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
- A connector put back to an earlier release has nothing answered until
  a person clears the record, and then starts nothing by itself.
- Work cut off by a restart waits for a person.

## Signs the decision was wrong

- Given work waits for want of a known asker, often.
- Most pages of an organization come to bear the mark, and runs find
  nothing.
- The reads of runs or the questions for askers show in the time of a
  request.
- A bot is started twice for one row.

## Errata

- 2027-01-01 — Decision 3 names the routes a cluster bot's process keeps
  with no run and names none of a desktop's. A registered bot's own
  credential keeps four, for that bot alone: its presence, reading its
  mail, taking it, and recording who opened its mailbox. A hub asks them
  while the bot is at no work, and what is read there keeps its mark.
- 2027-01-01 — A server that reads no runs cannot tell a place that
  names its runs from one that does not, so it answers a bot of an
  organization `unavailable`.
- 2027-01-01 — No bound was said of the runs a desktop holds open. It is
  100 for one session and bot, well above the turns and tasks a hub has
  open at once, so that a hub that ends none of its runs is found. The
  next is refused with 429.
- 2027-01-01 — A run that goes on in place of another that is still open
  ends that one as `cut_off` in the same transaction and takes its mark.
  A turn that is given back before it began keeps no run.
- 2027-01-01 — A registered bot's own credential keeps a fifth route with
  no run: the token of an app connection for its egress gateway, which
  asks for the bot's workspace and knows no run.
- 2027-01-01 — Decision 3 says how an instance goes back to an earlier
  connector, and not how a desktop does. The owner of a registered bot
  has it go back to an earlier one, by their session alone: the record
  of the bot and that of each session of the owner are cleared, and it
  is recorded.
- 2027-01-01 — A desktop asks garam with the bot's delegated token, and
  not with the bot's own credential, so the routes its hub asks while the
  bot is at no work take that token without a run too. It is issued as a
  cluster's is, for garam with `iam:message.send` alone. An answer to
  mail is among them, as a cluster's reply is: the hub names the run that
  wrote it while that run stands, and one it carries later bears the
  mark. An app connection's token is not: the hub knows which run its
  gateway asks for.
- 2027-01-02 — Decision 11 has a run told to stop in the change's
  transaction where garam-server makes the change, and else at its next
  request. A suspension and a removal from the organization are stopped
  so. Who may chat with the bot is the policy service's answer, which no
  transaction here holds, and a team, a role or a rule changes it. A run
  at work may make no request, so `serve machine` asks the service every
  30 seconds instead. A question it does not answer stops nothing: the
  run is asked of again.
- 2027-01-02 — Decision 14 has a wait be a row of `bot_automations`. It
  is one of `bot_waits`: an automation is its maker's, who reads and
  turns it on, and a wait is a run's, which nobody turns on and only the
  runs of that conversation read. It keeps the run that made it, and its
  time and its note of at most 200 characters, sealed. The mark with
  which its run begins is that of every run of the conversation by then,
  and not of the one that made it alone.
