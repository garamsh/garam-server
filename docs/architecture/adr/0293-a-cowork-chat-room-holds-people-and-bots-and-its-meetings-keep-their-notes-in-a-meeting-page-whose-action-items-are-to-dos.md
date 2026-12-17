# ADR 0293: A Cowork chat room holds people and bots, and its meetings keep their notes in a meeting page whose action items are to-dos

> Status: accepted
> Date: 2026-12-13

Drafted for #2885, under #2460 and the owner's mockup 14 (screen
`07-chat-room-meeting`). It extends
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
and
[ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md),
whose `chat_room` node has so far been a name with an empty body.

## Context

Mockup 14 makes a chat room a Cowork node where a space's people and
bots talk together, apart from Chat (a person and the bots they run) and
the Inbox (a thread for each counterpart, ADR-0289). A meeting starts in
a room: the room shows it as on, and the meeting's page opens beside the
talk, its body the notes, which a bot may be asked to take. An action
item written in the notes is a to-do. The organization's messages
(`org_messages`) are addressed to a participant or a group, and a room
is neither; the node's body is merged text, which a conversation is not.

## Decision

1. **A room's talk is kept by the node store, not by messaging.** On the
   platform, `cowork_room_members`, `cowork_room_messages` and
   `cowork_meetings` hang off the room's node (migration 000125) and
   are deleted with it when it is purged. A message is at most 32 KiB
   and is no version; a room's messages count against the Cowork's
   1 GiB with its nodes.
2. **Who is in a room.** A member is a member of the organization or an
   active registered bot of it; an agent has no name to show and is not
   one. A room holds at most 50. A member with `iam:document.write`
   sets who is in it; a member who posts, with `iam:chat.post`, joins
   it; anyone who reads the Cowork reads every room. A room in the trash
   is read and not written.
3. **A bot talks with its own credential.** A registered bot lists and
   posts a room's messages at
   `/orgs/{org}/registered-bots/{bot}/cowork/nodes/{node}/room/messages`,
   only in a room it is in; waking a bot when it is named is #2889's.
4. **A meeting is a page.** Starting one makes a `page` node in the
   room's drawer, or the drawer given, with the body given or the
   drawer's template, and records who started it and who is asked to
   take the notes (who then joins the room). A room has at most one
   meeting on; ending it keeps the record and the page. The notes are
   the page's body, written as any page is, with its versions.
5. **An action item is a to-do linked from the notes.** Adding one makes
   a `todo` node in the meeting page's drawer, or the drawer given, and
   appends `- [ ] [[path]]` to the page's body as a version of it.
6. **A personal room is a log beside its node.** On the desktop the room
   at path `a/b` keeps its members, messages and meetings as JSON lines
   in the file `a/b`, as a file node keeps its file, so a move or the
   trash carries it and purging deletes it. Its members are the person
   and the bots they run; the person's correspondents are not.
7. **The API is nine routes,** seven for members under
   `/orgs/{org}/cowork/nodes/{node}/room` (the room; its members; its
   messages, listed 50 at a time before a cursor, and posted; a meeting
   started, ended and given an action item) and the bot's two. None is
   watched by a trigger, so none is in the feed.
8. **The desktop draws screen 07.** A selected room fills the screen:
   the talk with its people and bots, `#` to link a page and `@` to name
   someone, both drawn as chips; and beside it the meeting on now, with
   its page's fields, notes, action items and an end, or a start that
   names the page and who takes the notes. Both spaces read it alike;
   the web console's room is a later issue.

## Consequences

- People and bots meet in one place that is part of the Cowork tree, and
  a meeting leaves a page and to-dos that the rest of the Cowork reads.
- A room's messages are not in the organization's feed or its message
  search, and a bot learns of a message by reading the room until #2889
  wakes it.
- The page polls a room every two seconds, as Chat does.
