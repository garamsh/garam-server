# ADR 0303: A person chats with the bots an organization placed on a cluster that `iam:bot.chat` allows, through the organization's chat

> Status: accepted; extends ADR-0274 and ADR-0289; decision 6 superseded by ADR-0360
> Date: 2026-12-14

Drafted for #2534, which the Chat screen of #2460 (section 3, mockup 14
screen `01-chat`) needs.

## Context

- **What the owner decided** (#2465 comment 7663696714, decision 2). A
  chat is with a bot I can run: this PC's bots, and the API and cluster
  bots I have permission for. A person and someone else's bot get a
  message in their Inbox instead. Mockup 14 words it as "Chat lists only
  the bots I run" (#2460 comment of 2026-12-13), which ADR-0289 decision
  1 built for this PC's bots.
- **What the hub holds.** `ParticipantService.Participants` is this PC's
  hub alone (#2465: chat is bounded by the machine), so the desktop had
  no list of an organization's cluster bots and no path to them.
- **What the platform holds.** An organization places a bot as a
  declaration of kind `Bot` on an instance of its default cluster
  (#2711, #2722) or of a cluster it connected; it reaches the policy
  service as `Iam::Bot` `grn:<org>/iam/bot/<declaration id>`
  (migration 000098). The organization's chat (ADR-0274) took a member,
  an agent or an active registered bot as a participant, not a declared
  bot, and `iam:chat.post` is decided on the organization alone, so no
  decision named which bot a person may chat with. No action of
  `iam:bot.*` was one a member is asked to chat.

## Decision

1. **`iam:bot.chat` is chatting with one bot the organization placed on
   a cluster,** principal a user and resource the organization or a
   bot. Owners, administrators and members hold it by role, so a member
   chats with every such bot until the organization narrows it with a
   forbid naming a bot, or a team or project the bot is in.
2. **A live declaration of kind `Bot` on an instance of the
   organization is a participant of its chat.** A tombstoned one, a
   declaration of another kind and a bot on a person's own cluster are
   not.
3. **`listChatBots` (`GET /orgs/{org}/chat/bots`) lists those bots that
   the caller may chat with,** under `iam:chat.read`, each asked
   `iam:bot.chat` on the bot as a probe and kept where the decision
   allows it, so a bot left out records no refused attempt. Each names
   where it runs: the instance's GRN, its name and whether it is the
   organization's default cluster.
4. **`postChatMessage` to such a bot asks `iam:bot.chat` on it** and
   answers 403 where it is denied; a message to any other participant
   asks nothing more. Reading a conversation stays `iam:chat.read`.
5. **The desktop chats with them through `MessageService`.**
   `ChatBots(org)` lists them through the signed-in account, and reaches
   `hubCore.chatBots`. `SendMessage` and `Conversation` given a bot's
   GRN post to and read the organization's chat instead of the hub, the
   owner standing for the person; such a chat carries no files, and has
   no hub events or waiting tasks. A participant of the hub is never
   named by a GRN, so the two do not meet.
6. **The bot's own side of a chat is not decided here.** As for any bot
   of ADR-0274, a message to a declared bot is kept with the
   conversation; how its process reads and answers it is #2534's
   follow-up (needs-sauce).

## Consequences

- The Chat screen of #2460 lists, beside this PC's bots, the cluster
  bots of the current organization the person may chat with, and writes
  to them with the same call.
- An organization limits who chats with a costly or sensitive bot with
  one forbid, which the list and the post both honour.
- Until a declared bot reads its chat, a message to it waits unanswered
  in the conversation.

## Signs the decision was wrong

- Organizations grant chat per bot more often than they forbid it,
  which would make a role-held action the wrong default.
- People expect a cluster bot's chat in their Inbox, as a message,
  rather than in Chat.
