# ADR 0384: Only the menu's current entry is unfolded, and a chat is a pane whose messages alone scroll, with a face on every bot and the reason no answer came

> Status: accepted; amended by
> [ADR-0389](./0389-the-menu-is-260-wide-its-bots-and-people-rows-unfold-a-phones-drawer-lists-entries-alone-and-unread-chats-are-a-dot.md) (what a phone unfolds)
> Date: 2026-12-22

The owner chose mockup C of the Chat review and asked for a console that
does not look complicated. It amends
[ADR-0355](./0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md)
decision 4 in what is unfolded, and
[ADR-0276](./0276-a-registered-bot-chats-through-its-own-credential-and-the-console-shows-the-chats-in-a-dock-and-in-its-list-column.md)
in how the list of chats is drawn. Their other decisions stand.

## Context

- **The menu showed more than the page needed.** Admin stood unfolded on
  every page and an entry the person had unfolded stayed so, which put
  Admin's lists beside a conversation.
- **The page scrolled as a whole,** so a long conversation took the
  composer and the bot's name off the screen, and it opened on its
  oldest message.
- **An unanswered message said nothing.** A bot that was stopped, or
  that had no way to a model, looked like one about to answer, and an
  answer appeared only when the page was loaded again.

## Decision

1. **The one entry that holds the page on screen is unfolded, and no
   other.** Nothing is unfolded by hand and nothing is remembered. The
   Chat row carries a + that starts a chat; the chats under it are one
   list in the order the server gives, with no headings.
2. **A conversation fills the pane beside the sidebar.** Its header is
   the bot's face and name, which opens the profile, and one line of
   state and place. The composer stays at the foot, and the messages
   alone scroll. It opens on the latest message, and somebody reading
   further up is left there as more arrives.
3. **The reader's words stand in a bubble at the right, everyone else's
   at the left under a face and a name.** A time is the clock, and a day
   is named once above its first message, in the reader's zone.
4. **A bot is drawn by its face wherever the console draws one, and a
   person by their initials,** one character where the name is in
   Hangul or another wide script.
5. **A message the bot has not answered says where it stands.** A bot
   reported working or starting is waited for, for five minutes. After
   that, or where it is reported neither, the console says that no answer
   came, why where the server's own records tell, and offers to send the
   message again. A reason the server does not give is not guessed.
6. **An open conversation is asked after while its tab is on show:**
   every two seconds in the minute after a send, every five while an
   answer is still awaited, every thirty otherwise, one question at a
   time and five seconds for its answer. The page is drawn again when
   something newer was said, and after thirty seconds for the states on
   it, and never on a question that failed, since a redraw that does not
   reach the console leaves the page and takes what is being written
   with it.
7. **An open conversation outlives a redraw that could not read it.**
   What was on show stays, with what is being written, and the console
   asks on until the server answers; the menu and its names stay as they
   were read last. A refusal is an answer and is shown.
8. **Below 768 pixels the list and the conversation are two screens,**
   and a conversation's own header, with a way back, takes the top bar's
   place.

## Consequences

- Moving to another entry's lists takes one click on the entry, which
  opens its first page; a list can no longer be looked at from another
  page.
- An open conversation asks the server more often than it did. A stream
  of messages would replace that, and is not built.
- A cluster's bot with no way to a model still reads Working in its
  header, since its place reports it running; the reason under the
  message is what tells the two apart.
