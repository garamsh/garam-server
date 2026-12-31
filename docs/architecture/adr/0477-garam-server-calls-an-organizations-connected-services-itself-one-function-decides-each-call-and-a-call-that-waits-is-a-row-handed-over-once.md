# ADR 0477: garam-server calls an organization's connected services itself, one function decides each call, and a call that waits is a row handed over once

> Status: accepted, not built; garam-server's part of garam's ADR-0483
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
     of it is there. A service that has both ways is two providers.
   - `Issue` and `IssueRegistered` refuse a connection whose provider has
     `mcpServer`, before they read its list. So its token never leaves
     garam-server but for that service.
2. **`connection.Caller` is a port of two operations**: the tools there
   are, and one call. The adapter for MCP speaks its streamable HTTP
   transport. garam's Slack app (ADR-0478) is the second.
   - It dials the origin of `mcpServer` alone and follows no redirect to
     another. A listing or a call ends after a minute and after 8 MiB.
   - A token the service refuses is renewed once in the place there is,
     and the call made again. A service that refused it did nothing.
   - What an adapter answers is one of four: done, with the answer; the
     service said no, with its words; never handed over; or not known.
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
5. **`bot_answerers` names the one person who answers for a cluster's
   bot.** A registered bot's owner stands for it with no row. Its email
   (ADR-0476) reads the same row and keeps no person of its own.
   - It is set with a session under `iam:bot.configure`, and is an active
     member. A member who leaves or is suspended is taken off by the
     statements that end a membership, and what is open waits.
   - Setting another moves the open rows of the Inbox in that
     transaction.

### One call

6. **A bot calls by two routes, `listBotConnectionTools` and
   `callBotConnectionTool`**, with its token and its run, on a PC and on a
   cluster alike. **One function decides each call**, in this order, and
   answers do, ask or refuse:
   - the run has not ended or been told to stop;
   - the bot has the row of decision 4, and the allow list still has the
     bot;
   - `iam:bot.tool-call` is allowed for the bot and its owner, with
     `context.tool` as `<connection>__<tool>`. Who asked does not bound a
     connector (garam's ADR-0481 decision 10);
   - the connection is `connected`;
   - the tool only reads: do;
   - the value is `allow`: do;
   - somebody answers for the bot, the arguments are 64 KiB at most and
     the bot has fewer than 20 open: ask. Else refuse, and say which.

   A run of the kinds `email` and any other restricted one is refused
   both routes by the closed list of its token.
7. **`connection_calls` has a row for each call that is no read**, made
   before anything is handed over. A read has the record of decision 12
   alone.

   | State | What it is | What can follow |
   |---|---|---|
   | `waiting` | asked and not answered | `handing`, `denied`, `canceled`, `lapsed` |
   | `handing` | committed before the service is dialled | `done`, `failed`, `unclear` |
   | `done` | the service did it | nothing |
   | `failed` | it certainly did not | `handing` or `denied` by a press, where it was asked |
   | `unclear` | nobody can tell | `handing` or `ended` by a press, where it was asked |
   | `denied`, `canceled`, `lapsed`, `ended` | over | nothing |

   - **Only a press takes a row back to `handing`**, and each press once.
     No sweep, no retry of a client and no restart does.
   - A row still `handing` after three minutes is `unclear`: the replica
     that handed it over is gone.
   - `failed` is for what was never handed over, a 4xx, an error of the
     protocol and a tool's answer that it failed. A 5xx, a timeout and a
     lost connection are `unclear`.
   - The bot repeats a request with a key of its own. The same key
     answers the same row, so a call whose answer was lost is not made
     twice.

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
   - It names the row and the digest of what was shown: the service, the
     account, the tool and the arguments. Another digest is refused, and
     the screen draws it anew.
   - Decision 6's function runs again but for its last two steps. What it
     refuses is `canceled`, with the reason.
   - The arguments are those of the row. The request carries none.
10. **What follows a press is one turn in the same conversation.** Its run
    names the one that asked and takes its kind, its askers, its mark and
    its depth, so it may do no more than that one could. It is no start of
    the limits' count.
    - Its body is garam's one line. The bot reads what the service
      answered by `readConnectionCall`, with that run alone.
    - For a registered bot the desktop begins it by `beginBotRun`, now or
      when the PC is back.
11. **A row is `canceled` in the transaction that ends its work**: the
    run told to stop by a person, the chat deleted, the task ended or
    given to another, the bot deleted or ended, the row of decision 4
    deleted, the connection disconnected. It is `lapsed` after 7 days of
    `waiting`, and an `unclear` or `failed` one that was asked is `ended`
    then too.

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
14. **A bot makes 120 calls a minute of one connection at most**, a
    setting of `serve`. Past it a call is refused with the time to try again.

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

These tests are part of 3 and 4: a gateway asks for the token of a
connection with tools and is refused; a bot presses its own ask and is
refused; the same press sent twice makes one call; a replica that stops
between the commit and the answer leaves `unclear`; a block written while
an ask waits refuses the press; no argument is in the log of any of them.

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
