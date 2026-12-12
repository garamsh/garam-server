# ADR 0264: The You space's screens are one chat for each bot or person, a mailbox with what needs the owner, and a tree of documents with search

> Status: accepted; amends ADR-0261
> Date: 2026-12-13

Drafted for #2806 and #2821. The number is the next free on `dev` when
the pull request was pushed (0263 is used by open pull requests).

## Context

- **What the owner decided** (mockups 8 and 9, #2460 comments 7655977994
  and 7656061235; mockup 8 wins over the #2460 body). The shell of
  ADR-0261 is built; its You space has Chat, Documents, Bots and Inbox,
  whose screens were laid out for the sidebar.
- **One chat for each bot (#2465).** The screens offered topics, threads
  of a bot's chat that the owner opened, renamed and closed.
- **What the core holds.** The core answers the conversations of a
  participant, each bot's mailbox, held messages, requests for grants,
  documents and their folders. It holds no kind of "choice" a bot asks of
  the owner, and no way to ask a bot about a document.

## Decision

1. **Chat is one chat for each bot or person.** The column lists those
   with a conversation, each with the time and one line of the last
   message; the + of its header finds anyone to start one with. The
   page offers no topics; the core's thread calls stay, unused by it.
2. **A message can carry files.** The composer attaches them and sends
   them with the message through `sendWithFiles`.
3. **Inbox is a column and the mail opened.** A choice of mailbox (the
   owner's own, or a bot's), the filters All, Needs you and Mail, and the
   rows of grant requests, held mails and mails. A bot's mailbox is read
   only. A held mail may also be allowed for good between its two
   (`approveMessage(id, true)`).
4. **Documents puts a search and the tree in the column,** the tree
   starting at its first folder; a search lists the titles that match. The
   - of the header makes a document or a folder where the selection is.
     A document's header names its folder, shows its editors, opens the
     folder's access pane as Share, and holds its details and removal.
5. **The tabs stay one for each screen** (ADR-0261, decision 4), so the
   mockup's tab for each chat or document is not built.
6. **Ctrl+T opens the menu of a new tab, Ctrl+W closes the tab shown**
   (from the second on), and Ctrl+K lists the commands with their keys.
7. **What the core cannot answer is left out, not faked:** the choices a
   bot asks of the owner, asking a bot about a document, the scope word
   of a folder, the live dot of a document row, and the organization tag
   of a mail. Each is an issue. The organization tag waits on a read
   of the organization of one item: ADR-0262 records the organizations a
   bot handled, and the core answers them for a bot, not for a mail or a
   document.
8. **Documents and Inbox place their lists in the column,** as Chat and
   Bots do. This amends decision 3 of ADR-0261, which left every other
   screen's list in the screen: the lists of Chat, Bots, Documents and
   Inbox are placed in the column through its slot, and the rest keep
   theirs in the screen.

## Consequences

- A person has one place to talk to a bot, and no thread to tidy.
- The owner reads another bot's mail without marking or answering it.
- The core's thread calls are code the page does not reach.

## Signs the decision was wrong

- People ask for topics back to keep one bot's work apart.
- People open a chat or a document in a second tab and cannot.
