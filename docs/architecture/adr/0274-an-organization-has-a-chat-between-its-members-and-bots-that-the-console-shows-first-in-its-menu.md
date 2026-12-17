# ADR 0274: An organization has a chat between its members and bots that the console shows first in its menu

> Status: accepted; who chats with whom superseded by
> [ADR-0321](./0321-chat-is-between-a-person-and-a-bot-bots-message-each-other-through-the-inbox-and-the-message-server-marks-where-a-sender-stands.md)
> Date: 2026-12-13

Drafted for #2816, under #2809 and the owner's mockup 8 (`OChat`). It
amends
[ADR-0260](./0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
decision 3 in one place: what the organization's menu lists.

## Context

The desktop hub already has a chat: a message is `{sender, recipient,
group, body, repliedTo, sentAt}`, a conversation is a peer with the last
message, and a person and a bot are the same participant
(`garam-desktop/internal/message`). The organization's data is checked
by the organization server (#2481), so the platform needs the same chat
as an API of the organization, and the web console needs a screen for it.
ADR-0271 left Chat out of Admin because it had no API.

## Decision

1. **A message is kept by the platform in `org_messages`,** with the
   desktop's fields: sender, a recipient that is a participant or a
   group, a body of up to 32 KiB of text without control characters, the
   message it answers and the time. The kind is `chat`: mail has its own
   queue (`registered_bot_mail`) and is not an organization's chat. A
   row belongs to one organization and is deleted with it.
2. **A participant is a member, an agent or an active registered bot of
   the organization,** and a group is one of its groups. A recipient of
   any other organization, or none at all, is refused alike, so the
   answer names nothing of another organization.
3. **A direct message is visible to its two participants and to no one
   else,** administrators included. A group's message is visible to the
   group's members. A group the caller is not in answers as one that does
   not exist.
   **A conversation outlives the participant who left.** A member who
   was removed, or a bot whose registration ended, is no longer a
   participant, but what they said to the caller stays the caller's to
   read and to mark read, and stays listed. A post to them is refused,
   and the read says so (`canPost` false) so the console shows no
   composer. A participant who never talked to the caller is not found,
   whether they are here or gone.
4. **Unread is a mark per reader and conversation** (`org_chat_reads`):
   the number of messages from others after the mark.
   - **The mark is where the reader got to.** A read names the last
     message the page showed (`upTo`), not the conversation's last, so
     what arrived after the page was drawn stays unread. A message of
     another conversation is refused, and a mark never moves back.
   - **A mark cannot pass a message that has yet to commit.** Posting
     takes an advisory lock of the organization before the message takes
     its sequence number, so within an organization the numbers are
     issued in the order the posts commit.
   - **A group's unread starts when the member joined**
     (`group_members.joined_at`, added by this migration; a member
     already in a group counts from the migration). What the group said before is readable
     and is not news.
5. **Two permissions decide, `iam:chat.read` and `iam:chat.post`,**
   granted to owners, administrators and members in every organization
   and checked per organization by the organization server. A reader who
   is not a member holds neither.
6. **The API is four routes under `/orgs/{org}/chat`:** the caller's
   conversations (`listChats`), one conversation's messages
   (`listChatMessages`), a post (`postChatMessage`) and a read mark
   (`readChat`). The browser's caller is always a member, so the sender is
   the caller and a request never names one. Both lists are read 50 to a
   page, newest first, and a page carries `next`, the `before` of the
   page after it, so no history is out of reach. A conversation page
   adds `canPost`, and the conversation list's `unread` counts every
   conversation, not only the page.
7. **The console lists Chat first in the organization's menu,** ahead of
   Bots, People, Products and Admin, where it is read with
   `iam:chat.read`. Its page lists the caller's groups and direct chats
   with an unread count on each (a group is marked `#`), opens one
   beside the list with its messages and a composer (Enter sends,
   Shift+Enter breaks the line), and marks the conversation read up to
   the last message it showed. Older messages and more conversations are
   reached by links that carry the cursor. The composer is shown where
   the participant is still here and the caller's `iam:chat.post` is not
   denied. New chat offers the other members, agents and the registered
   bots that are active, since those are the ones a message is accepted
   for. A person and a bot are drawn alike: only Admin says which is
   which.
8. **A read that was refused or never answered is said,** and is never
   shown as an empty chat. A name that no list gave is shown as the last
   segment of its GRN.
9. **Every word is from the catalogue** (ADR-0256), in English and
   Korean: `chat.*`, `nav.chat` and `shell.chat.*`.

## Consequences

- **The bot's side is not built.** A message to a bot is kept with the
  conversation, but the machine API through which a bot reads and
  answers is a separate piece of work (#2846), so a bot does not yet
  reply from the console. The permissions apply to a member (`Iam::User`)
  alone: a person and a bot are one participant for who is written to,
  not yet for who writes.
- **Where the screen differs from the mockup, on purpose.** The list of
  conversations is inside the page, not in the list column, which carries
  the menu and an entry's items (ADR-0260); and the mockup's floating
  Chats dock is not drawn (#2847). Also not built, each a feature of its
  own: the header's summary of who is in a group ("2 people, 2 bots") and
  its "+ Add", since the summary would tell a person from a bot where
  only Admin does; the composer's "@ to call a person or bot"; and the
  cards a message can carry (a deploy step, a document).
- **The feed does not watch the chat tables,** so `postChatMessage` and
  `readChat` are classified as writes no trigger watches.
- **An organization's chat is as long as the organization:** deleting it
  deletes its messages and read marks.

## Signs the decision was wrong

- **Administrators need to read a conversation they are not in.** That
  would be a permission of its own with an audit record, not a change to
  decision 3.
- **Pages of 50 are too few to read a day's chat.** The page size is a
  constant, and a longer one would not change the cursor.

## Declined

- **Reading the desktop's chat from the platform.** The desktop hub is a
  person's own machine; an organization's chat is the organization's, so
  it is kept where the organization server can check it.
- **One conversation per organization.** A member would see everything
  said to a bot they do not own.
