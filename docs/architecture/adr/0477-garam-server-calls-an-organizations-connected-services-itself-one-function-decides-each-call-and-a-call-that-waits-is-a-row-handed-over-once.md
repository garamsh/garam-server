# ADR 0477: garam-server calls an organization's connected services itself, one function decides each call, and a call that waits is a row handed over once

> Status: accepted, not built; garam-server's part of garam's ADR-0483;
> amends
> [ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
> (decision 5: a run that starts by itself is given what a connected
> service answers, and decision 8: a person's confirmation starts a task
> that bears the mark, where no restricted run wrote it) and
> [ADR-0476](./0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
> (decisions 1, 19, 20 and 22: who is responsible for a bot's email is a
> row of `bot_answerers`); decisions 1, 10 and 11 amended by
> [ADR-0478](./0478-garams-slack-app-commits-a-signed-event-before-it-answers-links-a-member-by-slacks-own-sign-in-posts-through-the-one-function-of-calls-and-deletes-what-it-read.md)
> (garam's Slack app is a third form of a provider, and the ask of a
> call's last words begins no turn and ends within 3 days)
> Date: 2026-12-31

garam's ADR-0483 says that each connector of a bot has two values, always
allow and always ask, what an ask shows and how it ends, and that an
organization's connection with an MCP server is called by garam-server.
This record is how. **A tool** here is one of a connected service.

## Contents
- Context
- Decision
- The order of the work
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

Read at `eab3a3eecd06e78c073bec0480a85c38006181a0`.

- **`platform/internal/connection` keeps an organization's connections**:
  the providers a deployment names, the tokens sealed, one place that
  renews them, and an allow list of bots. It hands a short access token
  to a gateway and calls no service itself.
- **A run says who asked and whether outside words are in it**
  (ADR-0475). A request of a bot names its run.
- **The Inbox has the kind `request`** (ADR-0467), and a chat's work is
  sealed under the organization's space key.
- **No route reads `audit_connection_tokens`.** The list of the access
  records is ADR-0473's.

## Decision

### A service with tools

1. **A provider's entry has either `mcpServer` or `hosts`.** The first is
   the address of its MCP server and, where the service asks for one, the
   `resource` its token is for. The second is what a gateway needs today.
   - One with both or with neither is refused as `serve` starts, and so
     is a provider that changed from one to the other while a connection
     of it is there.
   - `Issue` and `IssueRegistered` refuse a connection whose provider has
     `mcpServer`, before they read its list. So its token never leaves
     garam-server but for that service.
   - **A deployment lists a service in one of the two ways.** Two entries
     whose `mcpServer` and `hosts` are of one service name each other in
     `sameServiceAs`, and a bot is given one of them at most.
   - The calls to a provider's own endpoints follow no redirect. Where an
     answer carries `iss` it is compared with the provider's. `resource`
     goes in the authorization, the exchange and each renewal.
2. **`connection.Caller` is a port of two operations**: the tools there
   are, and one call. The adapter for MCP speaks its streamable HTTP
   transport. garam's Slack app (ADR-0478) is the second.
   - It dials the origin of `mcpServer` alone and follows no redirect to
     another. A listing or a call ends after a minute and after 8 MiB.
   - It declares no capability of a client, so no sampling, elicitation or
     roots is answered. It fetches no link, icon or `resource_metadata` a
     service names, and tries no request again by itself.
   - A token the service refuses is renewed once in the place there is,
     and the call made again. **The renewal is told which token was
     refused.** Under the row's lock it renews where that token is still
     the one kept, and answers the newer one where it is not. A service
     that refused the token did nothing.
   - What an adapter answers is one of four: done, with the answer; never
     run, with the service's words; never handed over; or not known.
3. **`connection_tools` keeps the list last read of each connection**:
   the name, the description, the schema, and whether it only reads. It
   is read as the connection is made and again when it is 10 minutes old
   and asked for, by one replica at a time.
   - `reads` is set only where the service answered `readOnlyHint` as
     true. The deployment named each provider, so its word is taken.
   - A tool that is not in the list last read is no read. The list is
     read again once before a call of it is refused as unknown.
   - A list is cut as garam's ADR-0223 decision 5 cuts one.

### Who has it

4. **`connection_bots` has a row for each connection a bot was given**:
   the value, `allow` or `ask`, who set it and when. The allow list there
   is says which bots may have one.
   - A row is made and changed with a session that may configure the bot
     (`iam:bot.configure`), and only where the allow list has that bot.
     Taking a bot off the list deletes its row in that transaction.
   - The migration makes a row with `allow` for each bot a list names, and
     for each live bot of a list that says "every bot". A bot made later
     has none until it is given one.
   - **`Issue` and `IssueRegistered` ask for the row as well as for the
     list**, so a connection taken from a bot, or never given to it, hands
     no token. `listConnections` says for each bot which it was given, and
     the desktop binds a stand-in by that. This comes with the migration,
     in one release.
   - **Every write of the list keeps to this**, those of a seat among
     them: approving a seat with a connection makes the row, the end of a
     registration deletes it, and `bot_seat_rights` keeps the value for
     the seat's next bot.
   - **A connection keeps the account the service named and a number that
     goes up each time it is connected.** Connecting again with another
     account or more scopes tells who may configure each bot that has it.
     Where who connected it leaves the organization, its administrators
     are told whose account it still uses.
5. **`bot_answerers` is the one table that names who answers for a bot,
   for its connectors and its email.** A registered bot's owner stands for
   it with no row while its registration is active.
   - Where the registration has ended and the bot has email, a row names
     who answers for that email, set under `iam:email-domain.manage`
     (garam's ADR-0482 decision 24). For a cluster's bot it is set under
     `iam:bot.configure`. Both take a session, and name an active member.
   - **One function sets it.** In its transaction the open rows of the
     Inbox move, the automation on new email is turned off (ADR-0476
     decision 19), the one before is told, and a row of `org_changes` is
     written.
   - A member who leaves, is suspended or whose account is erased is taken
     off by the statements that end a membership, and what is open waits.
     This is what ADR-0476 decision 22 has the end of a registration, a
     member and an account do to `email_settings`.
   - `email_settings` holds whether email is on and its value, and
     `email_readers` the people and teams beside the one who answers.

### One call

6. **A bot calls by two routes, `listBotConnectionTools` and
   `callBotConnectionTool`**, with its token and its run, on a PC and on a
   cluster alike. A request that names no run is refused with
   `bot.no_run`, from the first release of the two. **One function decides
   each call**, in this order, and answers do, ask or refuse:
   - the run has not ended or been told to stop;
   - the bot has the row of decision 4, and the allow list still has the
     bot;
   - `iam:bot.tool-call` is allowed for the bot and its owner **twice, in
     one batch: with `context.tool` as the connection's name, as a PC asks
     today, and as `<connection>__<tool>`. Either forbid refuses.** So a
     rule on the connection holds for a tool the service adds or renames
     later. "Blocked by a rule" on the bot's screen is the first of the
     two. Who asked does not bound a connector (garam's ADR-0481 decision
     10);
   - the connection is `connected`;
   - the arguments are 64 KiB at most;
   - the tool only reads: do;
   - the value is `allow`: do;
   - somebody answers for the bot and the bot has fewer than 20 open: ask.
     Else refuse, and say which.

   A run of the kinds `email` and any other restricted one is refused
   both routes by the closed list of its token.
   - **What a service answers is outside words**, its refusals among them.
     `callBotConnectionTool` and `readConnectionCall` raise the run's mark
     in the transaction before the answer goes out, in a run of every
     kind.
   - **They are the one exception to ADR-0475 decision 5's withholding.** A
     `given`, `automation` or `wait` run is given the answer and keeps its
     tools, as garam's ADR-0481 decision 9 has it. What it writes from
     then on bears the mark.
   - A tool's name, description and schema come from a provider the
     deployment named and raise nothing. The table of operations says
     both.
   - **A task that bears the mark starts by a person's confirmation.**
     `confirmTask` (ADR-0475 decision 7), pressed by a party of the task
     who may chat with the bot, stands for their own words "do this task".
     `startable` takes the task at the version they saw, and who confirms
     is the one who asked. The mark stays, on the task and on the run,
     which is given that task's words and nothing else that is marked. A
     change of the task takes the confirmation back. **A task that a run
     of a restricted kind wrote, `email` among them, is not started by
     it**: `startable` reads the kind of the run that wrote the task and
     of each that changed it.
7. **`connection_calls` has a row for each call that is no read**, made
   before anything is handed over. A read has the record of decision 12
   alone.

   | State | What it is | What can follow |
   |---|---|---|
   | `waiting` | asked and not answered | `handing`, `denied`, `canceled`, `lapsed` |
   | `handing` | committed before the service is dialled | `done`, `failed`, `unclear` |
   | `done` | the service did it | nothing |
   | `failed` | it certainly did not | `handing` by `allow`, `denied`, or `ended`, where it was asked |
   | `unclear` | nobody can tell | `handing` by `send_again` or `ended`, where it was asked; `done` or `failed` by an answer that comes late |
   | `denied`, `canceled`, `lapsed`, `ended` | over | nothing |

   - **Only a press takes a row back to `handing`**, and each press once.
     No sweep, no retry of a client and no restart does.
   - A row still `handing` after three minutes is `unclear`: the replica
     that handed it over is gone. An answer that comes late settles it as
     long as nothing was pressed.
   - **`failed` is for what was never handed over, and for an answer that
     can only come before a tool runs**: HTTP 400, 401, 403, 404, 405,
     413, 415, 422 and 429, and JSON-RPC -32700, -32600, -32601 and
     -32602. **Everything else is `unclear`**: a tool's answer that it
     failed (`isError`), any other error of the protocol, 408, 409, a 5xx,
     a timeout and a lost connection. For `isError` the ask shows the
     service's own words, marked as its own, as plain text with no link.
   - The bot repeats a request with a key of its own, unique for the bot
     and the connection. The same key answers the same row, so a call
     whose answer was lost is not made twice. The same key with another
     tool or other arguments is refused.

### An ask

8. **An ask writes three things in one transaction**: the row, a
   `request` in the Inbox of who answers for the bot, and, where the run
   is of a chat, the card of that chat. All three name the row, and
   whichever is answered, the row is what changes.
   - It is read by who answers for the bot. Whoever else is in that chat
     reads that it waits and for whom, and no argument.
   - The answer to the bot says that it was asked. The run ends as its
     turn does.
9. **`answerConnectionCall` presses it**, with the session of who answers
   for the bot. No bot's token is taken.
   - It names the row, the digest of what was shown, **the revision of the
     row, which goes up with each change of its state, and which press it
     is: `allow`, `deny`, `send_again` or `end`.** A press of another
     revision, or one that the state does not offer, changes nothing and
     is answered with the row as it is. `send_again` is taken of `unclear`
     alone. So a request that is sent twice, and a card left open on
     another device, send nothing again.
   - The digest is of the service, the account, the connection's number of
     decision 4, the tool and the arguments. The number is compared again
     as the token is opened. Another digest is refused, and the screen
     draws the row anew.
   - **Decision 6's function runs again without its last two steps, and
     with another first one.** That the run has ended is no refusal, since
     it ends with its turn. Asked instead: no person told the run to stop;
     the work it was on still stands; the bot is there, active and not
     switched off; its owner, where it has one, and each who asked in that
     run are active in the organization. What it refuses is `canceled`,
     with the reason.
   - The arguments are those of the row. The request carries none.
10. **What follows is one turn for the asks of a turn, once the last of
    them is answered**, as with garam's ADR-0432 decision 7. It is no
    start of the limits' count.
    - Its run names the one that asked and takes its kind and its askers.
      **Its mark is that of every run there was in the conversation**
      (ADR-0475 decision 5), and its depth the greatest of them.
    - It goes on in that conversation only where ADR-0475 decision 8 lets
      those askers go on in it. Otherwise it begins a new one on the same
      thing, which is given the calls and what was answered.
    - Its body is garam's one line. The bot reads what the service
      answered by `readConnectionCall`, with that run alone.
    - For a registered bot the desktop begins it by `beginBotRun`, now or
      when the PC is back.
11. **A `waiting` row is `canceled` in the transaction that ends its
    work**: the run told to stop by a person, the chat deleted, the task
    ended or given to another, the bot deleted or ended, the row of
    decision 4 deleted, the connection disconnected, by the erasing of the
    account that made it too. It is `lapsed` after 7 days.
    - `canceled` is for `waiting` alone. A row that is `handing` is left to
      end. One that is `unclear` or `failed` and was asked is `ended`, then
      and after those 7 days, and says what was not known.

### Keeping and telling

12. **`audit_connection_calls` has each call, a read among them**: the
    bot, its run and who asked it, the connection, the tool, whether it
    was a read, who allowed it and how it ended. ADR-0473's list of the
    access records reads it. A changed value and a changed answerer are
    rows of `org_changes`.
    - No argument, answer or word of a service is in it, in a log, a trace
      or an error.
13. **The arguments, the bot's line of why and the service's answer are
    sealed under the organization's space key**, bound to their row, and
    deleted 30 days after it ended. The columns are in `sealedTables`. The
    bot, the connection, the tool, the state, the times and the digest are
    in plaintext. The digest is keyed, so nobody tests a guess against it.
    - Of an answer 256 KiB is kept, and the rest is said to be cut. What
      is kept counts in the organization's storage.
14. **A bot makes 120 calls a minute of one connection at most**, a
    setting of `serve`. Past it a call is refused with the time to try
    again.

## The order of the work

| | What | After |
|---|---|---|
| 1 | `mcpServer`, `Caller`, the adapter for MCP, the tools' list (1 to 3) | garam's contract |
| 2 | `connection_bots`, `bot_answerers`, their routes and migration (4, 5) | garam's contract |
| 3 | the function, the calls, the record (6, 7, 12 to 14) | 1, 2, ADR-0475's runs |
| 4 | the ask, the press, what follows (8 to 11) | 3, the Inbox of ADR-0467 |
| 5 | the console: connecting, a bot's connectors, "Asks go to" | 2, garam's drawings |

3 is not turned on in a deployment before 4 is. A security review reads
1, 3 and 4 together.

These tests are part of 3 and 4:

- a gateway asks for the token of a connection with tools, and of one that
  was taken from the bot: refused;
- a bot presses its own ask: refused;
- a run that ended with its turn, then "allow": the call is made; the bot
  switched off or an asker gone meanwhile: `canceled`;
- the same press sent twice, and "allow" pressed on a second device after
  the row became `unclear`: one call;
- `isError` and a 409: `unclear`; a 422: `failed`;
- a replica that stops between the commit and the answer: `unclear`;
- a block on the connection's name while a tool of it is called, and one
  written while an ask waits: refused;
- a conversation that read outside words between the ask and the press:
  what follows is marked;
- a task written after a connector's answer: it starts nothing until a
  person confirms it; one an `email` run wrote: nothing even then;
- no argument in the log of any of them.

## Rejected alternatives

- **The desktop and a cluster's connector call the service**, with a
  token from garam. Each would keep asks of its own, a PC would decide
  over the organization's connection, and the token would be on it.
- **An ask as a kind of a chat's card alone.** Work with no chat has no
  card, and an answer elsewhere would not end it.
- **Trying an unclear call again where the tool says that this is safe**
  (`idempotentHint`). A service that is wrong about it posts twice, and
  the person can look first.
- **One table for these and for the sends of email.** An email has
  addresses, a thread and returns, and a call has a schema that differs
  for each tool. What they share is the Inbox's row.
- **Keeping the arguments for good, for the record.** They are what the
  organization writes to others, and the service has them.
- **The value in the bot's declaration.** A registered bot has none, and
  a cluster would then say what garam asks.

## Consequences

- `serve api` dials each connected service. A slow one holds its call for
  a minute and no other route.
- Another service with an MCP server is an entry of the deployment's file
  and a client registered there.
- A deployment that upgrades has its connections as before, since each
  provider there is has `hosts`.
- **Work that read a connected service gives other bots work that waits**
  for a person's confirmation. The task's screen says why.
- A service that marks no tool as a read has every call asked, where the
  value is "always ask".
- Who answers for a bot sees what it is about to send in work that others
  gave it.

## Signs the decision was wrong

- A connection's token is found outside garam-server.
- A call is made twice by one press.
- Rows stand as `unclear` for services that answer.
- An argument is found in a log.
- A provider needs a change outside its adapter.
- Asks lapse, since who answers for the bot does not look.

## Errata

- 2027-01-01: decision 7 says a call's request key is "unique for the bot
  and the connection". It is unique for the bot alone, as garam's
  contract (`callBotConnectionTool`) has it: the same `requestId` with
  another connection is 409 `connection.request_reused`.
