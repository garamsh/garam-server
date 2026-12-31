# ADR 0478: garam's Slack app commits a signed event before it answers, links a member by Slack's own sign-in, posts through the one function of calls, and deletes what it read

> Status: accepted, not built; garam-server's part of garam's ADR-0485;
> builds on ADR-0477, whose provider's entry gains a third form; amends
> [ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
> (decision 8: a call from Slack is one of the kinds that start a bot,
> and decision 9: the last words of such a run are posted in its thread)
> Date: 2026-12-31

garam's ADR-0485 says who may call a bot from Slack, which bot, what an
answer is and how long what was read is kept. This record is how
garam-server receives, links, starts, posts and deletes.

## Contents
- Context
- Decision
- The order of the work
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

What Slack's documents say, read on 2026-12-31:

- An event is answered within 3 seconds with a 2xx, or it is sent again
  up to three times: at once, after a minute and after five. Each has an
  `event_id` that is unique everywhere.
- **Where more than 95 in 100 deliveries of an hour fail, the app's
  events are turned off**, for every workspace, unless there were fewer
  than 1,000.
- A request is signed by an HMAC over its time and its raw body.
- `app_uninstalled` and `tokens_revoked` may come in any order.
- `chat.postMessage` takes no key against doing it twice, and about one
  post a second for a channel.
- A message that mentions the app in a channel it is in is two events,
  `app_mention` and `message.channels`, with an ID each.
- "Sign in with Slack" is OpenID Connect. Its token names the Slack
  person and the workspace, and it is a flow apart from the
  installation's.

## Decision

### The app and its workspaces

1. **`platform/internal/slackapp` is a domain of the base**, with its
   store in a package under it. Its tables are `slack_workspaces`,
   `slack_channels`, `slack_people`, `slack_events`, `slack_calls` and
   `slack_words`.
   - A provider's entry (ADR-0477 decision 1) may have `slackApp` in
     place of `mcpServer` and `hosts`: the app's ID and the file of its
     signing secret, beside the client there is. A second file may hold
     the next secret, and both are taken while one replaces the other.
   - An entry with it hands its token to no gateway, as one with
     `mcpServer`. Without one there is no such connector, and the route
     of decision 2 does not exist.
   - `slack_workspaces` binds a workspace's ID to the one connection that
     has it, unique among those that are not ended. An installation with
     no workspace, or one that another organization has, is refused as
     it is finished, and its token is revoked at Slack.

### Receiving

2. **`POST /slack/events` takes every event**, on the listener and by the
   rules of the mail service's notices: no session, no cookie, no other
   site's page. In this order, before anything is parsed:
   - a body over 1 MiB is refused as it is read;
   - the time in the header is within 5 minutes of now;
   - the signature holds over the raw body, compared in constant time.

   What fails is 401 with no word of which. Then the app's ID has to be
   this one's. Slack's question whether the address is garam's is
   answered only when it is signed as well.
3. **What starts something is committed before the 200, and nothing else
   is done before it.** No other service is called in that request. It
   has a second of the database's time, and past it answers 503, so that
   Slack sends it again.
   - `slack_events` has each `event_id` that wrote something, for a day.
     One that is there already is answered 200 and does nothing.
   - **A call is unique by its workspace, its channel and the message's
     time as well**, so the two events of one mention are one call.
   - **Every signed event that garam has no use for is answered 200**: a
     workspace that is not connected, a channel nobody was given, a
     message that calls nobody. One company's state can so never count
     as a failure of the app's.
   - A message that calls nobody writes no row and no log line. A gauge
     counts events by type and by what became of them.
4. **An end is an end whichever event tells it.** `app_uninstalled` and
   `tokens_revoked` each end the connection as disconnecting it does,
   and cancel what waits, in one transaction. One whose `event_time` is
   before the connection was made is of an earlier installation and does
   nothing.

### Linking

5. **`startSlackLink` sends a member to Slack's sign-in, and its return
   links them.** It takes a session of an active member of an
   organization with a workspace, asks for `openid` alone, and names the
   workspace.
   - The state and the nonce are random, kept as digests for 10 minutes,
     used once and bound to that session. Another browser's return is
     refused.
   - The ID token's signature is verified by Slack's published keys, with
     its issuer, this client as audience, its expiry and the nonce. **The
     workspace it names has to be the organization's own.** Slack's
     documents do not say that asking for one holds the person to it.
   - `slack_people` keeps the workspace, Slack's ID of the person and the
     member. The tokens are dropped unread but for that.
   - Both sides are unique. A Slack account that another member has is
     refused, and that member is not named.
   - The member has an Inbox row that says it was linked, and to which
     name in Slack. `org_changes` has the link and its end.
   - The statements that end or suspend a membership delete the row.

### What a message is

6. **One function, `sortMessage`, says of a message: nothing, a call of a
   member, a call of somebody else, or a deletion.** It reads the event
   and the rows, in this order:
   - it is of a bot or an app, garam's own posts among them, or an edit,
     or a notice of the channel: nothing;
   - it tells that a message was deleted: the words of it that are kept
     are deleted now;
   - it neither mentions the app nor stands in a channel with "each new
     message" for a bot: nothing, but for decision 8's thread;
   - **the channel is shared with another company, or the event does not
     say that it is not: a call of somebody else**;
   - the writer is of this workspace and has a row in `slack_people`,
     whose member is active: a call of a member;
   - else a call of somebody else.

   Its test has a line for each of these with the fields left out one at
   a time. None of them turns a call into a member's.
7. **`callee` finds the bot**: the name after the mention, else the bot
   of that thread, else the channel's. It looks among the bots that
   `slack_channels` gives that channel, whose connection's row is there
   and whose switch is on. A name is compared without case, by its
   longest match, and two that fit are asked back.
   - `slack_channels` has a channel, a bot, whether it is the channel's
     own and whether each new message starts it. It is changed with a
     session under `iam:bot.configure`, and only for a channel the app
     is in, by Slack's answer at that time.
   - What garam says to a caller alone is Slack's ephemeral message,
     which may not arrive. Nothing rests on it. It is sent once in ten
     minutes to a person in a channel.
8. **A member's call writes three rows in the transaction of its event**:
   `slack_calls`, `slack_words` with what was written, and an Inbox row
   of the bot of the kind `slack`, with the mark `no`, whose writer is
   the member. `startable` (ADR-0475 decision 8) takes it as given work,
   and the run's one who asked is that member.
   - The thing it is on is the thread. So each thread is a conversation
     of its own, and goes on by that decision's rule.
   - Names that Slack writes as IDs are turned into display names as the
     bot reads it and not before the 200.
   - **In a thread with a call, a linked member's later messages are kept
     beside it**, for the bot to read when it is called there again. What
     anybody else writes there is counted and not kept, and the bot is
     told how many it was not given.
   - A bot of a member's PC has the same row, and its owner's setting
     decides (ADR-0481 decision 11).
9. **A call of somebody else writes a row with the mark `yes`, and only
   where the bot's setting lets it answer them**, in a channel that is
   not shared. It is then the restricted task's. Else decision 7's
   sentence is sent, and in a shared channel none.

### Posting

10. **`connection.Caller` has a second adapter, for the app.** It has two
    tools: `list_channels`, a read, which answers the channels the bot was
    given, and `post_message`, with a channel, a text and a thread.
    - Every post goes through ADR-0477 decision 6's function, so the
      value, the ask, the row and the four ways to end are that record's.
      A channel the bot was not given is refused in it.
    - **The last words of a run of a call are posted by garam itself, by
      that function**, with the run as the key. A run so answers once.
      The bot does not call a tool for it.
    - For a restricted run the function asks whatever the value, and for
      an answer that is posted once the channel has become shared too.
      Whether it is shared is read from Slack, a minute old at most.
11. **What is posted is letters.** `&`, `<` and `>` are escaped, `parse`
    is `none`, `link_names` is not sent, `mrkdwn` is off and both
    `unfurl` are off. It is `text` alone, with no blocks.
    - That no form of a mention gets through is tried in a workspace of
      garam's own before the adapter is turned on, since Slack's
      documents say it of `link_names` and `parse` and only imply it of
      an escaped one.
    - The bot's name and picture go with each post. The picture is at an
      address with 128 random bits that opens that picture alone.
    - A text past 4,000 characters is cut at a paragraph into three at
      most, and what is left over is named as left out.
12. **One post a second goes to a channel**, by a row's lock that all
    replicas share.
    - An answer of 429 certainly did not post. It is tried again after
      the time Slack names, within the call's minute, and is `failed`
      past it. `ok: false` is `failed`, with Slack's word for why.
    - A timeout, a 5xx and a lost connection are `unclear`, and garam
      does not post again by itself.
    - The line that says the bot is at work is garam's own post. It is
      deleted once the answer is there. One that cannot be written or
      deleted holds nothing up.

### Keeping

13. **`slack_words` has a time to go in every row, from the start**: 3
    days after the message was written, and earlier, 24 hours after the
    run that read it ended. A minute's sweep deletes them.
    - The text is sealed under the organization's space key, bound to its
      row, and in `sealedTables`. The workspace, the channel, the person's
      ID and the times are in plaintext.
    - **The conversation goes with the last of its words**, by the way a
      deleted chat's is forgotten (`listBotChatForgets`). A desktop is
      answered the same list, and does it when it is next on.
    - A run still at work when its words go is told to stop, and its
      caller is told in the thread.
    - The answer is kept as the run's last words are.
    - In ADR-0479's list `slack_words` and `slack_people` are `out`.
    - Copies of the database hold the rows, sealed, for as long as a copy
      is kept. The privacy notice says how long that is.
14. **`slack_calls` has who called, the bot, the channel, the message's
    time and how it ended**, for 90 days, and no word. `listAccessLog`
    answers it, and the posts by `audit_connection_calls`.
15. **A workspace has 60 calls a minute**, a setting, beside ADR-0481's
    limits for a person and a bot. Past it a call is answered as one that
    waits. A message that calls nobody costs the signature and one read.

## The order of the work

| | What | After |
|---|---|---|
| 1 | `slackApp`, `slack_workspaces`, the route, `sortMessage`, ending (1 to 4, 6) | garam's contract |
| 2 | linking (5) | 1 |
| 3 | the adapter, posting (10 to 12) | ADR-0477's steps 1 to 4 |
| 4 | `slack_channels`, `callee`, a member's call, its answer (7, 8, 10) | 1 to 3, ADR-0475's given work |
| 5 | deleting (13, 14), in one release with 4 | 4 |
| 6 | the console's screens | 1, 2, garam's drawings |
| 7 | each new message of a channel | 4 |
| 8 | who is not linked (9) | ADR-0475's restricted task |

A security review reads 1, 2 and 4 together. These tests are part of
them:

- a changed body, an old time, another app's ID and no signature: 401,
  and no row;
- the same event four times, and both events of one mention: one call;
- a replica that stops after the commit: the call runs once;
- a link finished in another browser, for another workspace, with a used
  state: no row;
- a call by who is not linked, by a person of another company, by an app
  and in a shared channel: no given work;
- `<!channel>`, `<@U1>`, `@everyone` and a link in a bot's text: posted
  as letters;
- `unclear` is not posted again;
- four days on, no text of any call is in a table, a log or the bot's
  conversation.

## Rejected alternatives

- **Slack's socket in place of an address.** It needs no public address,
  but a connection kept open by one replica. An app of the Marketplace
  may not use it.
- **Working on an event before answering it.** Three seconds are over
  before a model began.
- **Answering at once and writing afterwards.** A replica that stops
  between the two loses the call, and Slack does not send it again.
- **Answering an unknown workspace with a 404.** Those count as failures
  of the app, and enough of them turn it off for everybody.
- **A bot's own tool call as the answer.** It would forget to, or answer
  twice.
- **Keeping Slack's token of each member.** Nothing is done with it.
- **A table of what to post.** ADR-0477's has the states already.
- **Reading the thread from Slack at a call.** The app may read it once a
  minute, for all of a workspace.

## Consequences

- garam-server has one more address that anybody can send to. What is not
  signed costs one HMAC of at most 1 MiB.
- The database being away for long makes Slack's deliveries fail, and an
  hour of that can turn the app's events off. Somebody then turns them on
  again at Slack.
- A bot does not know what others said in a thread before it was called.
- **A PC that is off keeps a conversation past its time**, until it is on.
- Answers have no bold letters and no code blocks at first.
- Another chat service brings its own way in, its own sign-in and its own
  adapter. The calls, the words and their deletion are then moved to
  names that say no service.

## Signs the decision was wrong

- Slack sends events again although garam was up.
- A call is answered twice, or by two bots.
- Rows of `slack_words` are older than 3 days.
- A post mentions somebody.
- Callers wait for longer than a minute before the line that says the bot
  is at work.
- `unclear` posts are often there after all.
