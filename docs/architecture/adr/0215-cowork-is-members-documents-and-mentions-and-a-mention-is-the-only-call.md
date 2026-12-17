# ADR 0215: cowork is members, documents and mentions, and a mention is the only call

> Status: accepted; superseded by
> [ADR-0245](./0245-cowork-is-removed-and-documents-chat-and-mail-take-its-role.md)
> Date: 2026-12-06

Drafted for #2238, which reserves no number. garam is read at
`4a4d082de6feb3fe1ff5541666b9be09556a4dc8`. Nothing was run.

## Context

cowork holds pages, channels, tasks and artifacts as separate things,
and keeps a mention as a list of names on a message
([cowork.md](../../../cowork/docs/cowork.md)). sauce decided that it
is
[members, documents and mentions](https://github.com/garamsh/discussions/discussions/6#discussioncomment-20172278),
picked the mockup that puts mentions first, with the organisation
chart as its Members page, and the PM decided M1 to M10 on #2238
([comment](https://github.com/garamsh/garam/issues/2238#issuecomment-7450260835)).
This record fixes the model the pull requests after it build.

What the code says today:

- cowork identifies every caller with the platform's `me`, which reads
  a session alone. **`/mcp` takes no bot token.** The platform can
  issue a bot a JWT for an app's deployment
  ([ADR-0209](./0209-a-bots-token-for-an-apps-deployment-is-an-unbound-jwt-of-garams-issuer.md),
  [ADR-0207](./0207-an-organizations-deployment-of-an-app-is-the-installation-it-holds-and-the-platforms-configuration-says-where-it-runs.md)),
  and cowork verifies none.
- **A platform group can hold a bot**: a membership is checked for its
  organization alone. A group carries role links and has no lead.
- **cowork's delivery principal exists in part.** Each organization
  has the installation, its permit to send to the organization's
  agents and bots, and its three machine operations. It cannot obtain
  a token those operations take: a platform app's exchange answers
  the policy service's JWT alone.

## Decision

**cowork is members, documents and mentions. A mention is the only way
one member calls another: what carries none is recorded and sent to
nobody.**

1. **Members.** A person of the organization and a bot of it are
   members alike, named by GRN and read from the platform's directory.
   cowork keeps no member record.
2. **Teams are cowork's.**
   - A team has a name, its members, and **exactly one lead**, a
     person or a bot, who is one of its members. A member may be in
     several teams, or in none, and is then listed under "No team" and
     mentioned by name. No team is made on its own.
   - A team may name one parent team, which makes the organisation
     chart. A parent changes nothing about who is called or who reads.
   - Changing a team is `cowork:team.write` and reading one is
     `cowork:team.read`, both on the organization: owners and
     administrators alone hold the first for now, every member the
     second.
   - A parent organises the Members page and nothing else.
   - Platform groups stay for permissions alone. A team grants no
     permission.
3. **A document is a page, extended.** A page keeps its identifier,
   content, links and GRN, and gains:
   - a **kind**: `note`, `meeting`, `task` or `conversation`;
   - a **scope**: `mine`, `team` or `organisation`, with the team
     where it is `team`;
   - an **owner**;
   - **attendees**;
   - for a task, an **assignee**, a **status** (`todo`, `doing`,
     `done`) and a **due date**. "Needs you" is not a status: it is
     shown while a question on the task is open (decision 8).
4. **Who reads a document.** The policy service's allow first, under
   `cowork:page.read` and `cowork:page.write`, then, where the
   document has a **reader list**, a place on it, which only narrows
   ([ADR-0128](./0128-a-cowork-channels-participants-narrow-what-the-platform-allows-and-grant-nothing.md)).
   - A `mine` document's list is its owner and attendees. A
     conversation migrated from a private channel keeps that channel's
     list.
   - Scope places a document and the reader list restricts it:
     `team` places a document under its team and restricts nobody.
     The migration never widens a private channel.
   - A document beneath another takes its scope, team and list.
   - Posts, mentions, work records, search, links and artifacts of a
     document are read by the same rule.
5. **Posts and mentions.**
   - A post belongs to a document. Threads stay.
   - A mention is recorded as **one row per target per call**: target,
     author, document, the post where there is one, the team where it
     was a team's, when it was read and done, its receipt and a
     refusal's reason.
   - A post that mentions calls each target. So does a mention placed
     in a document's body: once, when it first appears, its author the
     writer who added it. Editing around it calls nobody again, and
     removing it withdraws nothing.
   - **`@team` writes one row, for the team's lead**, a bot's as a
     person's. No other member is called.
   - **A mention grants nothing.** One whose target may not read the
     document is recorded as refused, and nothing is sent.
   - **A meeting's action item is a mention.** When the mentioned
     member accepts it, cowork makes a task document linked to the
     meeting and assigned to that member.
6. **The inbox is the mentions a member received.** "To me" is the
   rows whose target is the caller, "To my teams" the rows of a team
   the caller leads, and "Done" those marked done. A person's mention
   goes to the inbox alone: no email and no push.
7. **A bot's mention is delivered, with a receipt.** cowork posts it
   from an outbox to the bot's mailbox
   ([ADR-0194](./0194-a-bot-receives-the-messages-addressed-to-its-grn-by-long-polling-the-queue-with-its-own-token.md))
   under its organization's installation
   ([ADR-0129](./0129-cowork-acts-in-each-organization-as-a-principal-the-platform-issues-with-it-proving-one-deployment-key.md)),
   once per mention, and reads `getMessageStatus`.

   | Receipt | When |
   |---|---|
   | `queued` | recorded, and the message is not yet stored, `pending` or `claimed` |
   | `delivered` | the message is `completed` |
   | `picked up` | the bot's first tool call naming the mention |
   | `refused` | with its reason: the target may not read, the platform refused the post, the attempts are `exhausted`, or the message was swept undelivered |

   No bot is a special case. A bot with no mailbox reader, a bot on a
   PC among them, keeps its receipt at `queued`, and its card shows
   the bot's availability as the platform reports it.
8. **The work record belongs to the mention** and shows on its
   document. It is the bot's own report, written through MCP, tool
   names as reported, and cowork checks none of it. Only the mention's
   target writes it. A bot asks back by mentioning a person with the
   answers to choose from. The answer is a post that mentions the bot,
   delivered as any mention is.
9. **A bot's token is taken on `/mcp` and nowhere else.** It is
   ADR-0209's JWT for cowork's deployment. cowork verifies garam's
   signature, issuer, audience and expiry, takes the bot from `sub`,
   refuses a tool call on another organization than the bot's, and
   asks the policy service about the bot as about any caller. A
   person's CLI session is taken there as before.
10. **Channels and tasks are migrated into documents, once.**
    - A public channel becomes a conversation document, and a private
      one too, keeping its list as the reader list. Its scope is
      `team` where a team holds every participant, else
      `organisation`.
    - A direct message becomes a `mine` conversation whose attendees
      are its participants.
    - Messages keep their identifiers and gain the document. A task
      becomes a task document, its comments posts, its links document
      references.
    - Every existing page becomes an `organisation` note owned by its
      creator.
    - The migration calls nobody: a stored mention makes no row.
    - **It carries every forbid over.** Each existing forbid on
      `cowork:channel.*` or `cowork:task.*` gets the matching forbid
      on `cowork:page.*` for the migrated content, so no forbid stops
      covering anything.
    - The old tables are written no more, and are kept one release.
      Then the old routes and tools go. Nothing is deleted before.

Permissions, usage limits and A2A stay behind the screen: a team's
page links to the console, and cowork builds nothing for them.

## Consequences

- Messaging, tasks and delivery in
  [cowork.md](../../../cowork/docs/cowork.md) are rewritten, and it
  says which of the two models is built.
- It supersedes
  [ADR-0127](./0127-cowork-is-a-service-where-people-and-agents-co-edit-message-and-work-through-tools-an-ai-can-use.md)
  in part: point 4's channels, direct messages and tasks, point 6's
  delivery of a direct message that mentions nobody, and point 7's
  tool list and agent token.
- It supersedes ADR-0128 in part: the narrowing list is a document's,
  and public channels, private channels and direct messages stop being
  kinds of their own.
- No task-assignment notice is posted: assigning calls nobody. A call
  is a mention.
- **The migration's pull request is a change to a security boundary**
  and is verified on its own, with its own review: what was migrated
  is read under `cowork:page.*`, and the forbids it carries over
  (decision 10) are what keeps a forbid on `cowork:channel.*` or
  `cowork:task.*` covering it.
- A bot's JWT is bound to no key and cowork introspects none, so a
  stolen one, and a withdrawn bot's, is taken until it expires, at
  most an hour.
- **cowork needs a platform token for delivery.** The
  machine-listener token is unbuilt, so cowork cannot post. Issuing it
  is its own task, done before delivery.
- Later pull requests owe what the code does not give: the platform
  issues cowork a machine-listener token, the deployment names cowork
  in `GARAM_APP_DEPLOYMENTS`, and cowork verifies a bot's JWT.
- Interface 12 does not change.

## Rejected alternatives

- **Platform groups as teams.** A group carries role links, so editing
  a team would change permissions, and it has no lead.
- **A new documents table beside pages.** It would change identifiers
  and move content and links.
- **Calling every member of a mentioned team.** One post would start a
  hundred bots. The lead decides who works.
- **A bot's mention in a document's body only recorded.** The picked
  screen shows calls written there.

## Signs the decision was wrong

- Leads become a queue: calls wait on a lead that only forwards them.
- Members post what they expect to be seen without mentioning anyone,
  and it is not.
- A team scope is taken for privacy, and something is written there
  that others should not read.
- Receipts stop at `delivered` for bots that never call a tool.
