# ADR 0388: A bot mails another bot of its organization by the registered bot's mail routes, on a cluster too, and a cluster bot's token may comment

> Status: accepted; amends ADR-0251 decision 8 and ADR-0382 decision 2
> Date: 2026-12-22

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

## Context

- garam's ADR-0389 gives a cluster's bot the garam tools a desktop's
  bot has. Its tools call garam with the token
  [ADR-0382](./0382-a-clusters-bot-is-signed-a-token-for-garams-own-routes-by-the-issuers-identifier-and-a-listed-action-with-no-deployment-or-declared-service.md)
  signs, whose scope is a list of three actions.
- `send_mail` on a desktop is mail between bots, and nothing wakes the
  bot it reaches. `postMessage` is the queue a cluster bot's process
  polls, and a message in it starts a task, so the tool cannot post
  there.
- The mail routes of a registered bot
  ([ADR-0251](./0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md),
  [ADR-0255](./0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md))
  wake nobody. They took mail from members alone, and for a registered
  bot alone.
- Commenting on a page asks `iam:document.comment`, which the list does
  not hold, though the bot-worker role does.

## Decision

1. **The registered bot's mail routes carry mail between bots.** A bot
   of the organization, registered or declared on a cluster, sends with
   `sendRegisteredBotMail` and reads, takes and answers its own with
   the three routes beside it. `iam:message.send` is asked of the owner
   and the bot on the bot written to, on a send and on an answer to a
   bot. A bot cannot mail itself. No operation is added.
2. **A declared bot holds mail as a registered one does**, while its
   declaration is live, and members may write to it too.
3. **Mail is stored for a bot of the same organization alone**, and the
   store checks both ends as it writes. A bot of another organization is
   answered as one that is not there.
4. **An answer to a bot is mail for that bot**, naming the mail it
   answers. One piece of mail takes one answer, as before.
5. **Nothing is put in `messages`.** The mail waits until the bot reads
   it, so no send starts a task.
6. **A bot's send is recorded** in the send trace with the bot's owner,
   in the transaction that stores the mail.
7. **A gone bot's mail goes with it.** A tombstoned declaration or a
   deleted registration deletes what the bot holds and what it wrote. A
   registration that ended keeps its mail, as ADR-0251 has it.
8. **`iam:document.comment` joins the actions a cluster's exchange
   signs** for garam's own routes. Resolving a conversation asks it
   too; a comment that mentions someone asks `iam:message.send` beside
   it, which the list holds.

## Consequences

- The routes and the table keep the name `registered_bot` though a
  declared bot uses them.
- `BotMail.person` may name a bot. A reader that shows it as a person
  has to look at the GRN's type.
- A cluster's bot has two places a message can wait: its mailbox, which
  its process works through, and this mail, which it reads by its
  tools.
- A down migration deletes mail between bots and mail of declared bots.

## Rejected alternatives

- **`postMessage` with a flag that wakes nobody.** The queue's claim,
  lease and retry exist to have a message worked on. A message nobody
  claims would need a second reading path and a second retention there.
- **A new table and routes for mail between bots.** They would repeat
  the bounds, the taking and the one answer of the routes there are,
  and a bot would read two boxes.
- **Every action of the bot-worker role in the token.** The list exists
  so that a tool's action is added when a route needs it.

## Signs the decision was wrong

- Bots wait for answers that never come, because the bot written to has
  no turn in which it reads its mail.
- Members read a bot's mail as a person's because the field's name says
  person.
