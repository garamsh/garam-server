# ADR 0478: garam's Slack app commits a signed event before it answers, links a member by Slack's own sign-in, posts through the one function of calls, and deletes what it read

> Status: accepted, not built; garam-server's part of garam's ADR-0485;
> amends
> [ADR-0477](./0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md)
> (decision 1: a provider's entry has a third form, decision 10: the ask
> of a call's last words begins no turn, and decision 11: such an ask ends
> with the 3 days of what was read),
> [ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
> (decision 8: a call from Slack is one of the kinds that start a bot,
> and decision 9: the last words of such a run are posted in its thread)
> and
> [ADR-0413](./0413-a-deleted-chat-goes-in-one-transaction-and-the-name-of-its-conversation-is-kept-until-the-bot-says-it-forgot.md)
> (a registered bot is told to forget the conversation of a call from
> Slack)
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
- Errata

## Context

garam-server was read at `175c5485`. What Slack's documents say was read
on 2026-12-31 at `docs.slack.dev`, in the pages named:

- An event is answered within 3 seconds with a 2xx, or it is sent again
  up to three times: at once, after a minute and after five. Each has an
  `event_id` that is unique everywhere (`/apis/events-api/`).
- **Where more than 95 in 100 deliveries of an hour fail, the app's
  events are turned off**, for every workspace, unless there were fewer
  than 1,000 (the same page).
- A request is signed by an HMAC over its time and its raw body
  (`/authentication/verifying-requests-from-slack`).
- `app_uninstalled` and `tokens_revoked` may come in any order.
  `tokens_revoked` has two lists of the IDs of users, `oauth` for people's
  tokens and `bot` for a bot's (`/reference/events/tokens_revoked`).
- Revoking a bot's token deactivates the bot in that workspace and takes
  it out of its channels (`/reference/methods/auth.revoke`).
- The question whether an address is the app's has a `token`, a
  `challenge` and a `type`, and no app's ID
  (`/reference/events/url_verification`).
- An event has `authorizations`, one of the installations it is for. Its
  `team_id` is where a message came from and can be another. A shared
  channel sends one event and not one for each company
  (`/apis/slack-connect/`, `/enterprise/developing-for-enterprise-orgs`).
- `chat.postMessage` takes no key against doing it twice, and about one
  post a second for a channel (`/reference/methods/chat.postMessage`).
- A message that mentions the app in a channel it is in is two events,
  `app_mention` and `message.channels`, with an ID each.
- "Sign in with Slack" is OpenID Connect. Its token names the Slack
  person and the workspace, and it is a flow apart from the
  installation's (`/authentication/sign-in-with-slack/`).
- A person's ID is unique with their workspace's, and in an Enterprise
  organization over all of its workspaces
  (`/reference/objects/user-object`).
- Rotation of tokens cannot be turned off once it is on
  (`/authentication/using-token-rotation`). An event the app did not ask
  for before needs each workspace to go through the installation again
  (`/apis/events-api/`).
- Slack answers a token's exchange with `ok`, and permissions parted by
  commas (`/reference/methods/oauth.v2.access`). That is not the form of
  the OAuth standard, which `connection` reads.

What they do not say is the list of decision 17.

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
     has it, unique among those that are not ended.
   - An installation of a whole Enterprise organization, or of a workspace
     another connection has, is refused as it is finished. **Its token is
     dropped and not revoked**, since it may be the one the first
     connection uses, and the answer says that whoever looks after the
     workspace can remove the app in Slack and connect again. A token is
     revoked only where no connection that has not ended is of that
     workspace, read under a lock on the workspace's ID.
   - **One organization has one connection of this provider.** Connecting
     again with another workspace is refused until the first is
     disconnected.
   - `slack_people` and `slack_channels` are rows of a connection and are
     deleted in the transaction that ends it, with the words.
   - The exchange and the revoking read Slack's own form by a part of the
     provider's adapter, and any answer but `ok: true` is a refusal.

### Receiving

2. **`POST /slack/events` takes every event**, on the listener and by the
   rules of the mail service's notices: no session, no cookie, no other
   site's page. In this order, before anything is parsed:
   - a body over 1 MiB is refused as it is read;
   - the time in the header is within 5 minutes of now;
   - the signature holds over the raw body, compared in constant time.

   What fails is 401 with no word of which. Slack's question whether the
   address is garam's is answered then, after the signature and before the
   app's ID is asked, since it has none. In all else the app's ID has to
   be this one's.
   - Which connection an event is for is read from `authorizations`, and
     never from the workspace a message came from.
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
4. **An end is an end whichever event tells it.** `app_uninstalled` ends
   the connection as disconnecting it does, and cancels what waits, in one
   transaction.
   - `tokens_revoked` ends the connection only where its list of bot
     tokens names this installation's own bot user. **One that names
     people's tokens alone ends no connection**: it deletes the
     `slack_people` rows of those people, and nothing else. One that names
     neither does nothing and is counted.
   - One whose `event_time` is before the connection was made is of an
     earlier installation and does nothing.
   - An event may be lost while garam is down. A token that Slack says, at
     any call, is revoked or of an account that is gone ends the
     connection as the event does.

### Linking

5. **`startSlackLink` sends a member to Slack's sign-in, and its return
   links them.** It takes a session of an active member of an
   organization with a workspace, asks for `openid` alone, and names the
   workspace.
   - The state and the nonce are random, kept as digests for 10 minutes,
     used once and bound to that session. Another browser's return is
     refused.
   - **It is started by a browser's session alone.** The app's row opens
     garam's own page in the browser, which starts it with the session of
     the browser and signs the member in first where there is none. Where
     the browser is another member's, the page says so and starts
     nothing. The app reads its member's own link to know that it is done.
     An address the app could hand on would link whoever opened it.
   - The ID token's signature is verified by Slack's published keys, with
     its issuer, this client as audience, its expiry and the nonce. **The
     workspace it names has to be the organization's own.** Slack's
     documents do not say that asking for one holds the person to it.
   - `slack_people` keeps the workspace, Slack's ID of the person and the
     member. The tokens are dropped unread but for that.
   - Both sides are unique. A Slack account that another member has is
     refused, and that member is not named.
   - The member has an Inbox row that says it was linked, and to which
     name in Slack, which is read with the app's own token. `org_changes`
     has the link and its end.
   - The member ends it with their session. The statements that end or
     suspend a membership delete the row too.
   - Each way it can fail has its reason: `slack_other_workspace`,
     `slack_denied`, `slack_account_taken` and `slack_link_expired`.

### What a message is

6. **One function, `sortMessage`, says of a message: nothing, a call of a
   member, a call of somebody else, or a deletion.** It reads the event
   and the rows, in this order:
   - it tells that a message was deleted, a change that leaves a deleted
     message's mark in its place among them: the words of it that are kept
     are deleted now, and their conversation with them;
   - it tells that a message was changed: what is kept of it is deleted
     alike, and it calls nobody. **An event whose message has been edited
     is an edit, whatever its type**;
   - it is of a bot or an app, garam's own posts among them, or a notice
     of the channel: nothing;
   - it does not mention the app: nothing, but for decision 8's thread;
   - **the channel is shared with another company, or the event does not
     say that it is not: a call of somebody else**;
   - the writer is of this workspace and has a row in `slack_people`,
     whose member is active in the organization whose connection the
     workspace is: a call of a member;
   - else a call of somebody else.

   Its test has a line for each of these with the fields left out one at
   a time. None of them turns a call into a member's.
7. **`callee` finds the bot**: the name after the mention, else the bot
   of that thread, else the channel's. It looks among the bots that
   `slack_channels` gives that channel, whose connection's row is there
   and whose switch is on. A name is compared without case, by its
   longest match, and two that fit are asked back.
   - `slack_channels` has a channel, a bot, whether it is the channel's
     own, and whether the channel was shared with another company as it was
     given. It is changed with a session under `iam:bot.configure`, and
     only for a channel the app is in, by Slack's answer at that time. One
     that is shared then is refused in the first release.
   - **For a private channel, who gives it to a bot, or changes how it is
     used there, has to be in it**: they have a row in `slack_people`, and
     Slack answers at that time that this person is a member of the
     channel. Without either, or without an answer, it is refused as a
     channel that is not there. Taking a bot out of a channel needs
     `iam:bot.configure` alone.
   - **A registered bot is in a private channel only as long as its owner
     is in it.** That is asked of Slack before each call is handed out and
     before each post, a minute old at most, and no answer is no. A
     channel that becomes private is held to this from then on.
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
   - **Only the text the member typed is kept.** What Slack attaches, a
     shared message or a preview, is left out, and the bot is told that
     something was.
   - Names of people that Slack writes as IDs are turned into display names
     as the bot reads it and not before the 200, and a channel's by
     decision 14's function.
   - **In a thread with a call, a linked member's later messages are kept
     beside it**, for the bot to read when it is called there again. What
     anybody else writes there is counted and not kept, and the bot is
     told how many it was not given.
   - The caller's message is what is asked. Another linked member's words
     are given beside it, each with its writer's name, without the mark
     and as material: they ask for nothing, and their writer is not among
     who asked.
   - A bot of a member's PC has the same row, and its owner's setting
     decides (ADR-0481 decision 11). A desktop is handed a call only where
     it says that it deletes as decision 13 asks.
9. **A call of somebody else writes a row with the mark `yes`, and only
   where the bot's setting lets it answer them**, in a channel that is
   not shared. It is then the restricted task's. Else decision 7's
   sentence is sent, and in a shared channel none.

### Posting

10. **`connection.Caller` has a second adapter, for the app.** It has
    two tools: `list_channels`, a read, which answers the channels the
    bot was given, each by an ID of garam's own and by decision 14, and
    `post_message`, with a channel, a text and a thread.
    - What `post_message` answers is a sentence of garam's and marks
      nothing. `list_channels` gives names that somebody wrote in Slack,
      and marks the run as ADR-0477 decision 6 has it.
    - Every post goes through ADR-0477 decision 6's function, so the
      value, the ask, the row and the four ways to end are that record's.
      A channel the bot was not given is refused in it.
    - **The last words of a run of a call are posted by garam itself, by
      that function**, with the run as the key. A run so answers once.
      The bot does not call a tool for it. They are handed to it in the
      transaction that ends the run, and that the run ended by itself is
      no refusal.
    - **An answer to the ask of such a post begins no turn**, whether
      allowed or denied, which is the one exception to ADR-0477 decision
      10: the bot had finished. The row says how it ended, and the bot
      reads that when it is called there again. An ask of a tool that the
      bot called does begin its turn, and that turn's last words are
      posted as the call's.
    - **Every post, the last words and one by the tool alike, asks
      whatever the value where the channel is shared now and was not as it
      was given**, until who may configure the bot gives it anew on a
      screen that says that people of another company read there. The first
      release has no such screen, so there it goes on asking. For a
      restricted run it asks always. Whether it is shared, or about to be,
      is read from Slack, a minute old at most. No answer counts as
      shared.
11. **What is posted is letters.** `&`, `<` and `>` are escaped, `parse`
    is `none`, `link_names` is not sent, `mrkdwn` is off and both
    `unfurl` are off. It is `text` alone, with no blocks.
    - That no form of a mention gets through is of decision 17's list,
      since Slack's documents say it of `link_names` and `parse` and only
      imply it of an escaped one.
    - The bot's name and picture go with each post. The picture is at an
      address with 128 random bits that opens that picture alone.
    - A text past 4,000 characters is cut at a paragraph into three at
      most, and what is left over is named as left out.
12. **One post a second goes to a channel**, by a row's lock that all
    replicas share.
    - An answer of 429 certainly did not post. It is tried again after
      the time Slack names, within the call's minute, and is `failed`
      past it. `ok: false` is `failed`, with Slack's code for why, but for
      a code that says that Slack itself broke (`internal_error`,
      `fatal_error`, `request_timeout`, `service_unavailable`), which is
      `unclear`.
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
    - **A conversation goes with the first of the words it was given**,
      whether their time came or they were deleted in Slack. The run at
      work in it is told to stop, and its caller is told in the thread. A
      later call in the thread begins a new conversation, with the words
      that are still kept.
    - It goes by the way a deleted chat's is forgotten
      (`listBotChatForgets`). A desktop is answered the same list for its
      bots, which ADR-0413 did not do, and does it when it is next on.
    - While an ask of the call is open its work has not ended, and the 3
      days end the ask, in place of ADR-0477's seven.
    - **A run of a call writes no memory**: the tools that do are refused
      it. A document or a task it makes stays.
    - The answer is kept as the run's last words are.
    - In ADR-0479's list `slack_workspaces`, `slack_channels`,
      `slack_calls`, `slack_words`, `slack_people` and `slack_events` are
      `out`.
    - Copies of the database hold the rows, sealed, for as long as a copy
      is kept. The privacy notice says how long that is.
14. **One function, `channelLabel`, is the only way a channel's name leaves
    garam.** It takes the channel and who will read it. garam keeps no
    name of a private channel in a table or a log: the ID is kept, and the
    name is read from Slack as it is shown.
    - It answers the name of a public channel, and of a private one only
      where Slack says that the reader's linked person is in it, a minute
      old at most. A channel that is not known to be public, a reader with
      no link and an answer that did not come are "Private channel". An
      administrator and an owner are readers like any other.
    - `list_channels`, and a channel's ID in a message's text, are
      answered to a bot by who asked in its run and, for a registered bot,
      its owner: the name only where each is in the channel.
    - An ask, `listAccessLog`, `org_changes` and Inbox rows keep the ID
      and are drawn for each reader. The digest of an ask is over the ID.
    - A record in ADR-0479's file says "Private channel" for one, with no
      ID, and so do the routes of garam's staff.
    - A test gives a private channel a name of its own, and looks for it
      as somebody outside in each answer, row, log line and file.
15. **`slack_calls` has who called, the bot, the channel, the message's
    time and how it ended**, for 90 days, and no word. `listAccessLog`
    answers it, and the posts by `audit_connection_calls`.
    - **A workspace has 60 calls a minute**, a setting, beside ADR-0481's
      limits for a person and a bot. Past it a call is answered as one
      that waits. A message that calls nobody costs the signature and one
      read.
    - What is read of Slack for decisions 7, 10 and 14 is kept a minute in
      the database, for all replicas, and keeps within the times a minute
      Slack allows. Past them it is an answer that did not come.

### The app as it is registered

16. **The app is registered with this and nothing more.** A permission or
    an event that is added later has each company install it again.

    | Permission of the app | For |
    |---|---|
    | `app_mentions:read` | a call |
    | `channels:history`, `groups:history` | the events of new messages in the channels it is in, for a thread's later messages and what was deleted. No earlier message is read |
    | `channels:read`, `groups:read` | a channel's name, whether it is private or shared, and who is in it (7, 10, 14) |
    | `users:read` | a writer's display name |
    | `chat:write`, `chat:write.customize` | posting, with the bot's name and picture |

    - Of a person it asks `openid` alone, in decision 5's flow. It asks no
      permission of who installs it.
    - Its events are `app_mention`, `message.channels`, `message.groups`,
      `app_uninstalled` and `tokens_revoked`, all to `/slack/events`.
    - It has two addresses to return to: the one all connections have, for
      the installation, and `/v1/slack/link/callback` for decision 5.
    - **Rotation of tokens is off.** It can be turned on later and never
      off again. The token is sealed and used in one place.
17. **What Slack's documents do not say is tried in a workspace of garam's
    own, and the first pull request that builds this merges once each has
    its answer written here as an erratum or beside its test:**
    - whether `tokens_revoked` comes for an `openid` token, and as a
      person's account is turned off;
    - whether installing again gives the same bot token, and whether
      revoking one removes the app;
    - which event tells that a message with replies was deleted;
    - whether an edit that adds the mention sends `app_mention`, and what
      marks it;
    - whether both events of a mention say that a channel is shared, and
      which installation a channel's event names where both companies have
      the app;
    - whether the person's and the workspace's ID are the same in the
      sign-in as in an event, in an Enterprise organization;
    - whether a person's ID is ever used again for another;
    - whether an administrator has to approve again as a permission is
      added;
    - that `<!channel>`, `<@U1>`, `@everyone` and a link, escaped, stay
      letters;
    - which HTTP status a refused exchange has.

    None of them has garam do more than decisions 1 to 15 if the answer is
    the worse one. A call that is lost by it is.

## The order of the work

| | What | After |
|---|---|---|
| 1 | `slackApp`, `slack_workspaces`, the route, `sortMessage`, ending (1 to 4, 6) | garam's contract |
| 2 | linking (5) | 1 |
| 3 | the adapter, posting (10 to 12) | ADR-0477's steps 1 to 4 |
| 4 | `slack_channels`, `callee`, a member's call, its answer (7, 8, 10) | 1 to 3, ADR-0475's given work |
| 5 | deleting, names and the record (13 to 15), in one release with 4 | 4 |
| 6 | the console's screens | 1, 2, garam's drawings |
| 7 | later: who is not linked (9) | the first release, ADR-0475's restricted task |
| 8 | later: each new message of a channel, by garam's ADR-0485 decision 8 | the first release, its own drawing |

The app is registered by decision 16 and tried by decision 17 before 1
merges.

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
- `tokens_revoked` that names a person alone: the connection stands;
- a second organization that installs in the same workspace: refused, and
  the first still posts;
- a private channel given to a bot by who is not in it, and posting there
  after the bot's owner left it: refused;
- with "always ask", one call, one "allow": one post, and no new run;
- the first message of a thread deleted in Slack while another stays: the
  next call begins a new conversation;
- a post by the tool in a channel that was shared since: it asks;
- Slack's question of the address, signed and with no app's ID: answered;
- `unclear` is not posted again;
- four days on, no text of any call is in a table, a log or the bot's
  conversation, but for what the bot answered.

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
- **Being away for more than six minutes loses the events of that time**,
  calls and deletions among them. A deletion that was lost is made up for
  by the three days.
- Slack counts what is asked about a channel's people by the minute. A
  large company's screens then say "Private channel" to somebody who is in
  it, for that minute.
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

## Errata

- 2027-01-02 — decision 6's third line, "it tells that a message was
  changed", took each `message_changed` for an edit. Slack sends one as
  well where nobody changed the words: for the preview of a link it puts
  under a message, and for an answer in its thread, garam's own line
  among them. What is kept is deleted where the text, or the time of the
  last edit, differs from the message before the change, or where Slack
  does not say what was before. Else the event is nothing.
