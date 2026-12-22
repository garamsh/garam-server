# ADR 0381: A task is its page, its moves, questions and answers are sealed beside it, an index names who is in it, and giving one shares that page alone

> Status: accepted; builds garam's ADR-0377 on the platform, supersedes
> ADR-0380 decision 10 in part
> Date: 2026-12-22

Drafted by the worker building the tasks of the Cowork pages plan
(garam-server#166). garam's ADR-0377 decides what a task, a move, a
question and the Inbox are, and `lib/cowork` holds their rules. This
decides where the platform keeps them, what a reader of its database
learns, and how the page of a task is shared.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **An Inbox spans organizations and a page is sealed.** No index holds
  a property value (ADR-0356 decision 11), so finding the pages that
  name a person would open every page of every organization they are in.
- **A share reaches what is under the page.** Giving somebody a task by
  such a share would open the pages under it to them.
- **A page change woke bots.** A mention, an assignment and a meeting
  wrote a mail to each registered bot they named (ADR-0295). garam's
  ADR-0377 decision 12 ends that.
- **The page notices were read among an administrator's mail.**
  `listMyOrgMail` carried them (ADR-0380 decision 10), and garam's API
  now lists them by themselves and marks them read.

## Decision

1. **What was said is sealed under the page's key.** A move, a question
   and an answer are each a row of `cowork_task_moves`,
   `cowork_questions` and `cowork_answers`. What it says is in the one
   column `said`, sealed as a page's columns are (ADR-0379), and the
   three tables are among those the sealing, the rotation and `garam
   cowork unseal` go through. A question has one answer, by the primary
   key of the page and the question. No statement writes a question's
   `said` again but a resealing.
2. **The index names people and pages, and not what they are to each
   other.** `cowork_tasks` holds a task's page, when it last moved and
   when it was done. `cowork_task_people` holds one row for each
   principal its page names, whoever made it among them. A reader of
   the database learns:
   - that a page is a task, when it last moved, and when it was done;
   - which principals are in it, and so who works with whom;
   - who made each move, asked each question and answered it, and when,
     and when a question was taken back;
   - until when a person put a task off, and which notices they read.

   They do not learn a title, a note, a question, a label or an answer,
   which of the people is the assignee, or a status that is not done.
3. **A list opens only what its reader may read.** It takes the pages
   that name the reader from the index, asks the policy service for
   `document.read` on them in batches, and opens those. The counts are
   of the same pages. A done task is counted without being opened.
4. **A change of status or assignee is a move, however it is made.** A
   move, an answer, a value set on the page, a revert and a take-back
   all pass `document.Written`, which calls `lib/cowork`, and the move,
   the question, its line in the body, the share and the index are one
   transaction. `next`, `requested_by` and `origin` are refused in
   every other write with `cowork.server_property`, whoever manages the
   page, and a revert leaves them as they stand.
5. **Giving a task shares its page alone.** `cowork_shares.page_only`
   marks a share of the page and of nothing under it. The policy
   service is asked first whether the assignee may write the page and,
   for a member's bot, whether its owner may. Whoever may not is given
   the page alone to edit; one who is asked a question and may not read
   it is given it to view.
   - That takes `document.manage`, as any share does. Without it the
     task is refused with `cowork.task_unshared`.
   - It holds in every write that names a new assignee: a new task or
     page, a move, a value, a meeting and its action items.
   - The answer is used under the lock that sharing and moving take. If
     who reaches the page changed since, the service is asked again, up
     to three times.
   - A page under a list that does not hold the assignee is refused
     with `cowork.outside_list`, as any share of it is (ADR-0373).
   - Such a share is `permit … resource == <page>`. On a page that is
     listed only, its principals are in listings of their own, which
     pass on that page and not under it. It never gives `manage`, and is
     no part of who manages a restricted page.
   - A client that does not say `pageOnly` changes the role of such a
     share and never widens it.
6. **A task under no page is listed only.** Its maker manages it, a
   bot's owner in the place of a bot. The bot, the assignee and an
   assigned bot's owner edit it. A bot an organization runs has no person
   to manage one, so its task under no page is refused with
   `cowork.no_manager`.
7. **A bot an organization runs can be given a task and shared a page.**
   It is a bot declared on a cluster or a record of the organization,
   and has no owner but the organization, so the page is shared with the
   bot alone and `forOwner` is refused. It holds no `manage`. Its shares
   are deleted with it, by a trigger, and a switched-off one is refused
   by its switch on each request (ADR-0374).
8. **What a task is made from is checked before it is kept.** A chat
   message's reader is a party to the chat, a mail's its sender or
   recipient, and a room message, a comment or a page needs
   `document.read` on its page. One that is not there and one the caller
   may not read get the same 404, `cowork.origin`.
9. **No page change wakes a bot.** A mention, an assignment, a move and
   an answer write no message for one. A bot finds what is its turn in
   `listBotCoworkTasks`. A meeting still calls those it names when it
   starts.
10. **`cowork_notices` holds every notice of Cowork.** A row is of a
    page or of a copy, for a person or for a bot, and may name a
    comment. It keeps when it was read and no content.
    `listMyCoworkNotices` and `listBotCoworkNotices` answer them after
    asking `document.read`, and `listMyOrgMail` no longer does. A page
    whose turn is the reader's is in their tasks and not among their
    notices.
11. **A question is drawn from its record, and a text reader gets its
    words.** An export and a page read by a bot say the question, its
    buttons and its answer after its line. A bot that writes that body
    back has them taken out. A public page leaves the line out.

## Rejected alternatives

- **An index under a keyed hash of the principal.** The rows that name
  the page's shares and its author hold the same GRNs in plaintext
  beside it, so it would hide little and would need every row written
  again at a rotation.
- **A status in the index.** It would let the lists count without
  opening a page, and would tell a reader of the database how each
  person's work stands.
- **An ordinary share for an assignee.** It opens the pages under the
  task to them.
- **Sharing on behalf of an assigner who may not share.** Assigning
  would then be a way to share a page one may only edit.

## Consequences

- An organization's page that was a task before this gets the move that
  gave it, by its author, from migration `000187`. It reads the page's
  values, so it is applied with `000186`, before a page is sealed. One
  sealed earlier enters the index at its next change.
- The text of the forbid of a page that is listed only changed and its
  name did not. Migration `000187` marks every such page, so the feed
  writes its forbid again.
- An Inbox asks the policy service about every open task that names its
  reader, and is refused with 503 while the service cannot be reached.
- A bot's page read is longer by the questions on it.

## Signs the decision was wrong

- `listMyCoworkTasks` is slow for people named by many open tasks, whose
  pages it opens to sort them by stage.
- Assigners meet `cowork.task_unshared` often and share whole pages to
  get past it.
- Bots leave tasks waiting because nothing wakes them.
