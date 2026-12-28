# ADR 0467: A task and the Inbox are rows of the base sealed of their own, each table has one owner, and an organization's tasks are moved once with the pages left as they are

> Status: accepted, not built; builds garam's ADR-0475, supersedes
> ADR-0381, supersedes in part ADR-0395 (decisions 7, 9, 11, 13, 14 and
> 16), ADR-0434 (decisions 1, 3 and 4), ADR-0422 (decisions 5 and 9)
> and ADR-0383 (its notices)
> Date: 2026-12-28

garam's ADR-0475 says what a task, a question, the Inbox and a service
are, and which operations carry them. This record is how garam-server
keeps them, seals them, decides who reaches them, and moves the tasks
there are.

## Contents
- Context
- Decision
- What each earlier ADR keeps
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **A task's rows hang on its page.** `cowork_tasks`,
  `cowork_task_moves`, `cowork_questions` and the errand's tables name a
  page by a foreign key, their words are sealed under the page's key,
  and who may read a task is who may read the page.
- **Six other packages name a `cowork_*` table in their SQL**:
  accounts, chats, contacts, organizations, presence and seats. Nothing
  says which package a table belongs to.
- **The base borrows from Cowork.** Chat, mail and skills are
  sealed through `platform/internal/document/seal` under
  `cowork_space_keys`.

## Decision

### Whose table is whose

1. **Every table has one owner, in one list a test reads.** The list
   names each table of the schema and the package that owns it. The test
   fails for a table with no owner, and for a package whose queries name
   a table of another across the line between base and service, but for
   what a short list of exceptions gives with a reason. That list only
   gets shorter.

   | Owner | Tables |
   |---|---|
   | the base, new | `tasks`, `task_people`, `task_links`, `task_moves`, `task_questions`, `task_answers`, `task_errands`, `task_errand_questions`, `task_errand_answers`, `task_errand_events`, `inbox_rows`, `org_services`, `service_erasures` |
   | the base, by its present name | `cowork_space_keys`, and every table that is not named here |
   | Cowork | `cowork_nodes`, `cowork_node_versions`, `cowork_changes`, `cowork_block_marks`, `cowork_bot_writes`, `cowork_comments`, `cowork_copies`, `cowork_files`, `cowork_blobs`, `cowork_blob_pieces`, `cowork_object_deletions`, `cowork_page_bytes`, `cowork_live_states`, `cowork_live_updates`, `cowork_live_checkpoints`, `cowork_pins`, `cowork_publications`, `cowork_shares`, `cowork_meetings`, `cowork_room_members`, `cowork_room_messages`, `cowork_wakes`, `cowork_runs`, `cowork_draft_keys`, `cowork_errand_reads`, `cowork_errand_pages`, and `cowork_events`, new |
   | nobody after the move, dropped a release later | `cowork_tasks`, `cowork_task_people`, `cowork_task_moves`, `cowork_task_laters`, `cowork_tasks_unread`, `cowork_questions`, `cowork_answers`, `cowork_notices`, `cowork_errands`, `cowork_errand_events`, `cowork_errand_questions`, `cowork_errand_answers` |

   - `org_skills` and its two tables, and `bot_memory_owners`, are the
     base's by subject and are read and written by Cowork's package.
     They stand in the exceptions, and so does a bot's memory, which is
     pages. Both are served while Cowork is off.
   - Contacts rank by `task_people` in place of `cowork_task_people`.
     Presence reads a page in hand by the interface of decision 3, and
     the organization its pages' counts and managers.
2. **Imports go from a service to the base alone.**
   `platform/internal/document` may import a package of the base through
   what it declares. No package of the base imports it or one under it.
   `platform/internal/api` and `platform/internal/cli` compose both. A
   test reads `go list -deps` and fails otherwise. This is the edge
   structure.md lets a decision refuse.
   - `document/seal` moves to `platform/internal/seal`, below both, and
     the passes over sealed rows to the package that owns the keys. Each
     owner gives them its own part of `sealedTables`.
   - **A service's table may name `orgs`, `users` and
     `cowork_space_keys` by a foreign key, and a service may have a
     trigger on a table of the base that writes its own rows.** The base has neither on a service's table. An ID of
     the other side is kept with no foreign key.
3. **A service is one interface the base declares** and the composition
   root passes in, by its name. Its parts are the lines of garam's
   ADR-0475 decision 2: previews, who of some principals may read some
   links, what an errand read, on and off, events to take, and erasing.
   - A call that must hold with a write of the base is given the
     transaction, as a sibling's declared surface already is. A service
     that makes a task in its own transaction does so by the base's.
   - **Locks are taken in one order**: the organization, the task, the
     page. A service that holds a page only makes a new task, which
     nobody else can hold.

### A task's rows

4. **`tasks` holds the head and the text in two sealed columns.** The
   head is the title, status, due, assignee, accountable, next,
   requested_by and origin. So a list opens the head alone.
   - In plaintext beside them: the ID, the organization, the version,
     when it was made, last moved and done.
   - `task_moves`, `task_questions` and `task_answers` hold what was
     said sealed, with who and when in plaintext. No statement writes a
     question's words again but a resealing, and the primary key gives a
     question one answer (ADR-0381 decision 1).
   - `task_people` has one row for each principal in it, and says for
     the added readers alone what they are. `task_links` holds the
     service and the ID of what is linked, in plaintext, since it is
     asked from the page's side.
   - Whether a task has comments is open in garam's ADR-0475. They would
     be one more table of this shape, `task_comments`, in the migration
     that needs it, and change nothing else here.
5. **Each row is sealed under the organization's space key, by a key of
   its own** derived from the space key with the task's kind and ID, and
   is bound to its organization, table, column, row and key version, as
   a page's columns are (ADR-0379). A row copied to another task or
   organization does not open.
   - The rows are in `sealedTables`. So the pass, `garam cowork rotate`,
     `rewrap`, `status` and `check` go over them, and no command is new.
   - **They have no plaintext form**, as a card has none. No task is
     made without the key, and `garam cowork unseal` leaves them and
     says so.
   - OpenBao out of reach answers 503, and nothing is saved over what
     does not open. One that does not open is listed with no words and
     keeps no other back.
6. **What a reader of the database alone learns:**
   - which principals are in a task and which only read it, who made
     each move, question and answer, and when;
   - when it was made, last moved and done, and which pages it links;
   - who has an errand on it, with which bot, and the errand's state;
   - of the Inbox, that a row of a kind is there for somebody, what it
     links, and their marks.

   They do not learn a title, a word, a button, a due time, a status
   that is not done, whose turn it is, or who of the people has it.
7. **The size is bounded**: garam's ADR-0475 decision 3 for one task,
   and the thirty an hour a bot has. The rows are counted with the
   organization's storage.

### Who reaches a task

8. **The policy service is asked of the organization, and the task's
   people decide the rest**, as for a chat. `iam:task.read`,
   `iam:task.write` and `iam:task.errand` are actions on `Iam::Org`. The
   type `Iam::Task` is declared for its GRN with `@caller("none")`, and
   no task is told to the policy service.

   | Role | `task.read`, `task.write` | `task.errand` |
   |---|---|---|
   | owner, administrator, member | yes | yes |
   | worker | yes | no |

   - `task.errand` is a person's alone. `iam:message.send` is asked
     beside `task.write` where a bot gives work to, asks or mentions
     somebody the task does not name.
   - A bot's token needs the scope, and its owner is asked as for a
     page (ADR-0351). The list of scopes a cluster's bot may ask
     (ADR-0382) gains the two. A token for `iam:document.*` alone
     reaches no task.
   - The rest is garam's ADR-0475 decision 5 over `task_people`, read in
     the transaction of the write. Whoever is not in it gets 404, as for
     one that is not there. An administrator is asked the same.
   - An added reader is of the organization. A person removed from it,
     suspended, or a bot that is switched off reads nothing, whatever
     `task_people` still says.
9. **What an organization forbade goes on being forbidden.** Before an
   organization's tasks open, each of its forbids that names
   `document.read`, `document.write` or `document.errand` on more than
   single pages gets a twin for the `task.*` action, for the same
   principals. A condition that says something of a page cannot be
   carried, and the twin is written without it, so it forbids more and
   never less. The twins are listed to the owner as ones they may
   change. A permit is not carried: the roles hold the actions already.
10. **A bot its organization runs asks for a person where one asked.**
    ADR-0434's one person of the turns it holds is `requested_by`. With
    none or with two the bot is itself, where the assignee is a person
    or a bot with an owner. Where nobody in the task would be a person
    it is refused with `task.no_person`. No right on documents is asked
    of anyone.
11. **A task whose people go does not get lost.** A sweep, since the
    head is sealed:
    - an assignee who left or was deleted: garam makes a `return` to
      whoever asked for it;
    - nobody active in it: the oldest active owner of the organization
      becomes accountable for it, and has a row in their Inbox;
    - a seat that is filled or deleted, as `MoveSeatTasks` does now,
      with no page shared and no right to share asked.

### The Inbox

12. **`inbox_rows` is one table of references**: whose, of which
    organization, kind, link, when, the three marks, and the service and
    number of an event. One row for each reader and thing. Whatever
    makes the thing writes the row in its own transaction, and a move
    writes the row of each party.
    - It holds no turn, no title and no word. A list opens the heads of
      the tasks it shows, and the menu's number the heads of the
      reader's open tasks, as today.
    - A row is read by its owner, and a bot's by its owner too. The
      right to what it links is asked as the row is shown.
    - Mail to a bot stays in its queue and has no row.
    - A row read or done is deleted a year after it last changed, one of
      an open task never.
13. **A service's events are rows of its own table until they are
    taken.** `cowork_events` has the number, an order, the
    organization, the kind, one reader and the link, and is written in
    the transaction of the change, for those who may read alone.
    - **One taker for each service**, under an advisory lock, in any
      `serve api`. It is woken by a notification and looks every ten
      seconds. It takes in the order of the numbers' writing, and in one
      transaction inserts the Inbox row and marks the event taken. The
      number is unique in `inbox_rows`, so an event is one row though it
      were given twice.
    - Each event is marked for itself and there is no cursor, so one
      whose transaction ended late is not passed over.
    - One that fails is tried again after a growing wait, up to an hour,
      and is set aside after ten times. It holds back what follows it
      on the same link and nothing else. The gauge
      `garam_service_events_waiting` says how old the oldest is and how
      many are set aside.
    - A taken one is deleted after 7 days. `gone` hides the row at once
      and deletes it after 30.
    - The base asks nothing of what the event says but that its reader
      is of the organization and its link is the service's. It writes
      no other field.

### Off, and erased

14. **`org_services` says whether an organization has a service on**,
    with who changed it and when. No row is on. `iam:org.update` changes
    it and an organization event says so.
    - One check before every Cowork route answers `service.off`, a bot's
      and an errand's token too, and a test fails for a route with none.
      The live connections of its pages end within a minute.
    - Rotation, resealing, counting and erasing go on. A meeting that
      comes due meanwhile calls nobody, then or later.
    - It is refused until the organization's tasks are moved.
15. **Erasing is asked of every service and ends with its answer.**
    `service_erasures` has a row for each person or organization and
    service: when it was asked and when it was done.
    - **A person**: the steps of [users.md](../users.md) §Erasing it go
      on as they are, with one more that asks each service. A service erases in steps of its own, each of
      which does nothing the second time, and answers done or not yet.
      The `users` row goes when each has said done. The look every
      minute asks again, and `garam_account_deletions_stuck` counts one
      that waits.
    - **An organization**: `DeleteOrg` asks after the clusters and
      before the last statement, once the right was asked again
      (ADR-0422 decision 8). It answers `org.services_busy` past 20
      seconds. From the first question on nothing takes the deletion
      back and it lapses no more, since a part of the organization may
      be gone: the look every minute goes on with it.
    - A service that is off is asked too. A program that does not know a
      service there are rows of refuses to erase and says so.
    - A test reads the schema after a service said done and fails where
      one of its columns still names the person. The cascades stay as
      the second guard and are no longer what does the work.
    - The hour and the seven days are garam's ADR-0420's, and the files
      of an organization still go seven days after it (ADR-0422 decision
      11).

### An errand

16. **`task_errands` and its three tables are the base's**, with
    ADR-0395's states, runs, limits, sweep and triggers. What a
    conversation read, and which pages its owner let it have, stay
    Cowork's, by the task's ID, the bot and the conversation's number.
    - **Before a write on the task** the base asks the service, in the
      transaction, whether everybody in the task may read all that was
      read. **Before a write on a page** Cowork asks the base for the
      errand's state and for whether the task counts as read for the
      page's readers. Each is ADR-0395 decision 14's rule from its side.
    - A person added to a task with an errand on it is a new reader, and
      the next write asks.
    - The owner's press is recorded by the base and told to Cowork for
      the pages, in one transaction.
    - `iam:task.errand` is asked of the organization for the task, and
      `iam:document.errand` still of each page.

### The move

17. **An organization's tasks are moved whole, once, by the server.**
    Every page that is a task and is not in the trash gives a task with
    the page's ID.

    | From | To |
    |---|---|
    | the page's title | the title, cut at 100 characters |
    | its body | the text, less its question lines, where it fits the limit and holds no file; else empty |
    | `assignee`, `accountable`, `status`, `due`, `next`, `requested_by`, `origin` | the head |
    | the page | a link, the first |
    | moves, questions, answers | the same, with their IDs, writers and times |
    | put-offs, notices of the task | the marks of its Inbox rows |
    | notices of a mention or a reply | Inbox rows of kind `event` |
    | errands with their questions, answers and events | the same; one that was `working` is `stopped`, and its owner starts it again |
    | a seat's tasks on their way | the same, by the task |

    - **The page is not written to.** It keeps its body, its properties,
      its comments and its shares. Who only had the page is not in the
      task, and who is in the task keeps the page.
    - The words are opened and sealed again under the task's keys in
      memory, and are in no log and no table between.
    - A page in the trash gives no task. Taken out, it is a page.
18. **It goes on where it stopped and makes nothing twice.** Each `serve
    api` looks for organizations not yet moved. One process takes one
    under its lock, in transactions of 100 pages. IDs are those there
    were and an insert that finds its row does nothing. When none is
    left it compares the counts of each kind and marks the organization
    moved, in the transaction that freezes the old rows.
    - Until its mark an organization's tasks and Inbox answer 503 with a
      time to ask again, and its chats and pages are served. Cowork
      writes `cowork_notices` until then and `cowork_events` after.
    - **A page that does not open is not guessed at.** It is listed by
      its ID, in the log and by `garam tasks status`, gives no task and
      holds back nobody. Its old rows are kept, and are not dropped
      while it is listed. A key that cannot be had is no such page: the
      organization waits.
    - The release that moves is deployed with `api.recreate: true`, as
      no older process may write the old rows meanwhile.
19. **The way back is open until somebody changes a task.** A trigger
    refuses every write of the old rows of a moved organization but
    their deletion, so that they stand as they were and a person can
    still be erased from them.
    - `garam tasks back`, with every `serve api` stopped, deletes the
      new rows, takes the marks away and lets the old rows be written.
      Then the release before is deployed.
    - Where anything was made or changed since the move it refuses and
      says how many. `--lose-changes` does it all the same. After that
      the way is forward, by a repair.
    - The database is backed up before the move, as before every
      release that changes stored words.
20. **The old tables are dropped by the release after**, whose migration
    refuses while an organization is not moved or a page is listed under
    decision 18.

### The routes

21. **The old operations answer 410 from the organization's mark on**,
    and the rest is garam's ADR-0475 decisions 21 and 22. The web's
    screens for tasks and the Inbox go in a release before the move, so
    what still calls an old operation is a desktop and a cluster's
    connector of before. `/console/inbox` then opens the console and
    says where the Inbox is. The garam console stays, and gets the
    switch of decision 14; what it manages is garam's ADR-0476.
    - The old operations' code after the mark is one handler. It reads
      no table but the mark.

## What each earlier ADR keeps

| ADR | Changed | Stands |
|---|---|---|
| 0381 | all of it is superseded: 1 to 3 by decisions 4 to 8 here; 4: a page's value is no move; 5 and 6: giving shares nothing and a task has no page to manage; 9 and 10 by 12 and 13 | 7, that such a bot can be given a task, and that its shares go with it; 8, on what a task is made from; 12, for pages and tasks alike. `page_only` stays, as a share a person makes |
| 0382 | the list of scopes gains `iam:task.read` and `iam:task.write` | all else |
| 0383 | a notice is an event of decision 13 | all else |
| 0393 | a seat's tasks are moved with no page shared | the seat and its sweep |
| 0395 | 7: the tasks, done tasks and notices of every organization are one Inbox and `listMyTasks`; 9, 13, 14 and 16: the task is no page; 11: `iam:task.errand` beside `iam:document.errand` | 1 to 6, 8, 10, 12, 15 and 17 to 20, and that each organization is read apart |
| 0422 | 5: a deletion does not lapse once a service was asked; 9: a service's rows go by its answer, and the cascade after it | all else |
| 0434 | 1 and 3, by decision 10; 4: no right on documents is asked | 2 |

A card points at no task's question any more, and `TaskAnswered` goes
with the old tables ([messaging.md](../messaging.md) §A bot's cards).

## Rejected alternatives

- **A schema or a database role for each service.** The list and its
  test find the same mistakes, and one program would hold both roles.
- **A policy entity for each task.** Every move that changes its people
  would be a write to the policy service, for a rule a row answers.
- **Sealing under a key of the service.** The base's tasks would close
  with a service's key.
- **The status in plaintext**, for counting by the database. It would
  tell who is behind with what to whoever reads the database.
- **A cursor over the events.** It passes over what commits late.
- **Moving as each task is opened.** Both forms would be live for as
  long as anybody's task was not opened.
- **Writing both forms for a release.** Every rule that changed, who
  reads and what a value does, would have to hold in both.
- **New IDs with a table from old to new.** The same ID makes the move
  repeatable, and a link of before finds its task.
- **Taking the page away after the move.** Its comments, versions and
  shares are its readers'.

## Consequences

- An organization's tasks are out of reach for the minutes of its move.
- Whoever read a task only because a folder was shared with them reads
  it no more. They still read the page.
- A member whose organization's default role is to view may make tasks.
- A forbid with a condition on pages forbids tasks more widely than
  before, until its owner narrows it.
- An assignee and a status on a page change nothing any more, and an old
  page still shows the ones it had.
- Work on a page nobody is told of: whoever relied on that has the
  events of garam's ADR-0475 decision 12 alone.
- For a release the old rows are kept beside the new ones, sealed, and
  rotation goes over both.
- Every service adds its answer to an erasure, and one that never says
  done keeps an account from going, which the gauge shows.

## Signs the decision was wrong

- The list of exceptions grows.
- `garam tasks status` lists pages after the move.
- Events are set aside, or the oldest that waits is older than a minute.
- An account or an organization waits for a service past its hour.
- The heads opened for the menu's number show in the time of a request.
