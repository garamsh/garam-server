# ADR 0467: A task and the Inbox are rows of the base sealed of their own, each table has one owner, and an organization's tasks are moved once with the pages left as they are

> Status: accepted, not built; builds garam's ADR-0475, supersedes
> ADR-0381, supersedes in part ADR-0395 (decisions 7, 9, 11 to 14 and
> 16), ADR-0434 (decisions 1, 3 and 4), ADR-0422 (decisions 5 and 9)
> and ADR-0383 (its notices); a table is added by
> [ADR-0470](./0470-a-task-keeps-a-row-for-each-change-that-says-who-made-it-when-and-to-which-parts-and-no-word-of-it.md);
> decision 12 is amended by
> [ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
> (a message to a bot has a row);
> the tables of a bot's email are of the base by
> [ADR-0476](./0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md);
> decision 1 amended by
> [ADR-0479](./0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)
> (the list says what a company's data has of each table);
> decision 16 is amended by
> [ADR-0492](./0492-the-errands-read-and-let-rows-lose-their-two-foreign-keys-with-the-tasks-errands-and-triggers-hold-what-the-keys-held.md)
> (the migration in which two foreign keys go)
> Decisions 17 to 21 are superseded by
> [ADR-0499](./0499-no-task-of-before-is-moved-and-every-organization-is-marked-moved.md)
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
   | the base, new | `tasks`, `task_people`, `task_links`, `task_moves`, `task_questions`, `task_answers`, `task_comments`, `task_errands`, `task_errand_questions`, `task_errand_answers`, `task_errand_events`, `inbox_rows`, `org_services`, `service_erasures`, `task_moving` |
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
     trigger on a table of the base that writes its own rows.** The base
     has neither on a service's table. An ID of the other side is kept
     with no foreign key.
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
   - `task_moves`, `task_questions`, `task_answers` and `task_comments`
     hold what was said sealed, with who and when in plaintext. No
     statement writes a question's words again but a resealing, and the
     primary key gives a question one answer (ADR-0381 decision 1).
   - `task_people` has one row for each principal in it, and says for
     the added readers alone what they are. `task_links` holds the
     service and the ID of what is linked, in plaintext, since it is
     asked from the page's side.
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
     each move, question, answer and comment, and when;
   - when it was made, last moved and done, and which pages it links;
   - **who has it, where somebody has a bot of theirs do it**: an errand
     is its assignee's, with which bot and in which state;
   - of the Inbox, that something came to somebody, of which kind and of
     what, and their marks. **A row put off until a time says that it
     was that person's turn**, and one put away while a question is
     closed that it was answered or taken back.

   For a task with neither an errand nor a row put off they do not learn
   who of its people has it or whose turn it is, but may guess it from
   who moved it when and to whom a row came. They never learn a title, a
   word, a button, a due time or a status that is not done.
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
   - **An errand's token takes the two scopes for its own task alone.**
     The exchange admits `iam:task.read` and `iam:task.write` beside
     `iam:document.read` and `iam:document.write` (ADR-0395 decision
     12). A route of the base that such a token may use names its task
     in the path, and it is refused where that is not the errand's,
     before `task_people` is read. So being the owner's bot opens none
     of the owner's other tasks.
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
9. **What an organization forbade everywhere goes on being forbidden.**
   Before an organization's tasks open, each of its forbids of
   `document.read`, `document.write` or `document.errand` that reaches
   every page of it gets a twin for the `task.*` action: one on the
   organization, on what is in it, or on anything. It is for the same
   principals and of the same status, so a draft's twin is a draft.
   - A condition that says something of a page cannot be carried. The
     twin is written without it, so it forbids more and never less.
   - **A forbid on a page or a folder gets none.** Pages are a tree and
     tasks are not in it, so a twin would forbid every task. The owner
     is shown those rules in a list, and what they protect is kept by
     decision 17, which asks who may read each page as it is moved.
   - The twins are shown to the owner as rules they may change. A permit
     is not carried: the roles hold the actions already.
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
    organization or none, kind, link, what it is of (a move, a question,
    a comment, a card, a mail or an event's number), when, and the three
    marks. A row is one thing that came to one reader and is not written
    again but for its marks. Whatever makes the thing writes the rows in
    its own transaction.
    - A task given, a question, an answer, a return and a finish make
      one for those they call on or tell, and a comment one for each
      party and whoever it mentions, never for who did it.
    - It holds no turn, no title and no word. A list opens the heads of
      the tasks it shows and what each row is of, and the menu's number
      the heads of the reader's open tasks, as today.
    - **Lists are paged by link**, whose rows are answered together.
    - A row is read by its owner, and a bot's by its owner too. The
      right to what it links is asked as the row is shown.
    - Mail to a bot stays in its queue and has no row.
    - A row is deleted a year after it came, but for one that asks
      something still open.
13. **A service's events are rows of its own table until they are
    taken.** `cowork_events` has the number, an order, the
    organization, the kind, one reader and the link, and is written in
    the transaction of the change, for those who may read alone.
    - **An event of no organization** is a comment on the copy of a
      personal page its owner shared, as `cowork_notices` has them now.
      Its link is the copy. Who may read it is asked of the copy's
      shares and never of an organization, as the event is told and as
      the row is shown. No organization's switch or move holds it back,
      and it goes with the copy or with either person.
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
    - The base asks nothing of what the event says but that its link is
      the service's and its reader is of the organization, where it has
      one. It writes no other field.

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
      on as they are, with one more that asks each service. A service
      erases in steps of its own, each of which does nothing the second
      time, and answers done or not yet. The `users` row goes when each
      has said done. The look every minute asks again, and
      `garam_account_deletions_stuck` counts one that waits.
    - **An organization**: `DeleteOrg` asks after the clusters and
      before the last statement, once the right was asked again
      (ADR-0422 decision 8). It answers `org.services_busy` past 20
      seconds. From the first question on nothing takes the deletion
      back and it lapses no more, since a part of the organization may
      be gone: the look every minute goes on with it.
    - **An organization is closed as its erasing begins.** From the
      first question every route of it answers `org.deleting` to
      everybody, but for the request that deletes it, and its bots'
      tokens are refused.
    - **No service holds the date back.** A service declares, beside its
      steps, what becomes of each of its columns that can name a person
      or an organization: the row goes, or the value does. An operator
      is told as soon as one try fails. Where a service has not said
      done half an hour after the date, or for an organization after
      it was first asked, the base runs that declaration
      itself in the transaction that ends the erasing, records that it
      did, and leaves the objects of files to the list of those to
      delete. So the erasing is over within the hour. It is the one
      write of the base to a service's tables, by the service's own
      statements, and a test runs it alone over rows of every table.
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
    - **The routes under an errand stay a closed list**, the base's in
      it by name: `getTask`, `listTaskMoves`, `moveTask` for ADR-0395
      decision 13's four, `listTaskQuestions`, `listTaskComments`,
      `commentTask`, and the errand's own keeping, asking and handing
      back. `getTask` answers it the previews of its links. Every list of
      tasks, the Inbox, a new task, a change of the text, the people or
      the links, and deleting are not in it. A route added later is
      refused until it is named.
    - They work with Cowork off, where the conversation has read no page
      and each of Cowork's own routes answers `service.off`.
    - A preview it is shown is a page read, and one it may not read by
      itself is `hidden`.
    - `cowork_errand_reads` loses its foreign key to `cowork_nodes`, and
      `cowork_errand_pages` its own to `cowork_errand_questions`, in the
      move's migration, since what they name is the base's from then on.
      Both are deleted when the base says that the task or its
      conversation is over.

### The move

17. **An organization's tasks are moved whole, once, by the server.**
    Every page that is a task gives a task with the page's ID, but for a
    template and a page of a bot's memory, whose values make none (garam
    ADR-0436). What `cowork_tasks_unread` still lists is read into the
    index first, and an organization with any left waits.

    | From | To |
    |---|---|
    | the page's title | the title, cut at 100 characters |
    | its body | the text, less its question lines, where it fits the limit and holds no file; else empty |
    | `assignee`, `accountable`, `status`, `due`, `next`, `requested_by`, `origin` | the head |
    | the page | a link, the first |
    | moves, questions, answers | the same, with their IDs, writers and times |
    | notices of the task | Inbox rows of the move each is of, with whether it was read |
    | whose turn it is, and until when they put it off | an Inbox row of the move or question that made it so, and its `later` |
    | notices of a mention or a reply, those of no organization too | Inbox rows of kind `event` |
    | errands with their questions, answers and events | the same; one that was `working` is `stopped`, and its owner starts it again |
    | a seat's tasks on their way | the same, by the task |

    - **The page is not written to.** It keeps its body, its properties,
      its files, its comments and its shares. Who only had the page is
      not in the task, and who is in the task keeps the page.
    - **Nobody reads by the move what they could not read before it.**
      Each person and bot the page names, and the owner of each bot, is
      asked of the policy service for `document.read` on it. Whoever may
      not is left out of the task's people, a bot with its owner. The
      task keeps its title, text and history for the others, who could
      read all of it on the page: moves, questions and answers asked the
      same right.
      - An assignee left out: garam makes a `return` to the first of
        whoever asked, whoever is accountable and an active person who
        manages the page that may read it, with a note that says why.
      - Whoever asked, left out: the same order names who takes their
        place. Whoever is accountable is left out with nobody in their
        place. An open question to somebody left out is taken back.
      - With nobody who may read it the task is held, as one in the
        trash is (below).
      - Whoever is left out is told nothing, as their lists said nothing
        of it before. An errand of theirs is `over`.
      - A policy service that does not answer has the organization wait.
    - The words are opened and sealed again under the task's keys in
      memory, and are in no log and no table between.
    - **A task that nobody may see yet is moved and held.** That is the
      task of a page in the trash, and one with nobody who may read its
      page. All of it is kept in the new tables, it is in no list and no
      Inbox, and every route answers as if it were not there. Taking the
      page out of the trash opens it, after asking who may read as
      above, and deleting the page for good deletes it, each in the
      transaction of the page. Where nobody could read it, the sweep of
      decision 11 asks again once a day. The trash is emptied by hand
      alone, so old tables that waited for it might never go.
    - The notices of no organization are moved by themselves, as one
      piece with a mark of its own.
18. **It goes on where it stopped and makes nothing twice.** Each `serve
    api` looks for organizations not yet moved. One process takes one,
    under the lock every write of an organization's pages takes, and
    first writes in `task_moving` that it is being moved. It then copies
    in transactions of 100 pages. IDs are those there were and an insert
    that finds its row does nothing.
    - **While it is being moved no page write changes a task.** Each
      reads the mark under that lock. One that would change a task's
      assignee, status, due time or accountable, make a page a task or
      make it none is refused with 503 `cowork.tasks_moving` and a time
      to ask again. So is one that puts a page that is a task, or a page
      above one, in the trash, takes one out or deletes it for good.
      Every other write goes on, and a title or a body written after its
      page was copied stays on the page.
    - Its tasks and Inbox answer 503 meanwhile, and its chats and other
      pages are served. Cowork writes `cowork_notices` until the mark of
      the end, and `cowork_events` after.
    - **What ends an errand, a membership or a bot meanwhile does so in
      both forms**, since the triggers of both are there.
    - When none is left it takes the lock again, copies the errands'
      states and the notices once more, compares by ID that each old row
      has its new one or is listed, and marks the organization moved, in
      one transaction. A row whose page went with its organization or by
      an erasing is no longer there to compare.
    - **A page that does not open is not guessed at.** It is listed by
      its ID, in the log and by `garam tasks status`, gives no task and
      holds back nobody. Its old rows are kept, and are not dropped
      while it is listed. A key that cannot be had is no such page: the
      organization waits.
    - The release that moves is deployed with `api.recreate: true`, as
      no older process may write the old rows meanwhile.
19. **The way back is open until somebody changes a task.** A trigger
    keeps the old rows of a moved organization from saying anything
    else. It refuses a new row and any change, but for what has to go on
    until they are dropped:

    | Let through | Since |
    |---|---|
    | a deletion | a page, a person and an organization are erased |
    | the sealed value with its key version, where the transaction says it reseals | rotation goes over every row, and one refused would stop it for the organizations after |
    | `bot_name` and `bot_look` of an errand | an account's erasing takes them out |
    | an errand's state, its reason, its times, session and run, and the event that records it | the triggers on the trash, bots, sessions, suspensions and memberships end one, and refused they would refuse the change itself |

    A test does each of these on a moved organization: a rotation, an
    erasing, a page to the trash and gone, a bot switched off and
    deleted, a member suspended and removed, a session ended.
    - `garam tasks back`, with every `serve api` stopped, deletes the
      new rows, takes the marks away and lets the old rows be written.
      Then the release before is deployed. An errand that ended
      meanwhile has ended in the old rows too.
    - Where anything was made or changed since the move it refuses and
      says how many. A page counts whose assignee, status or due time
      was set since, or that went in or out of the trash, as the old
      rows no longer say what it says. `--lose-changes` does it all the
      same. After that the way is forward, by a repair.
    - The database is backed up before the move, as before every
      release that changes stored words.
20. **The old tables are dropped by the release after**, whose migration
    refuses while an organization is not moved or a page is listed under
    decision 18. An operator who has looked at one that will not open
    lets it go with `garam tasks leave`, which names it. Nothing of the
    trash is lost by it, since its tasks were moved and held.

### The routes

21. **The old operations answer 410 from the organization's mark on**,
    and the rest is garam's ADR-0475 decisions 21 and 22. The web's
    screens for tasks and the Inbox go in the release that moves, once
    the same work was seen done on the desktop and the phone, so what
    still calls an old operation is a desktop and a cluster's connector
    of before. `/console/inbox` then opens the console and
    says where the Inbox is. The garam console stays, and gets the
    switch of decision 14; what it manages is garam's ADR-0476.
    - **An old list under `/v1/me` reads the organizations not moved
      yet** and names each moved one `unavailable`, which the desktop
      draws as one it could not read. Where all of the caller's are
      moved it answers 410. The new lists do the same the other way
      round: one not moved yet is `unavailable`, and the page token
      holds its place (ADR-0395 decision 7).
    - The old operations' code of a moved organization is one handler.
      It reads no table but the mark.

## What each earlier ADR keeps

| ADR | Changed | Stands |
|---|---|---|
| 0381 | all of it is superseded: 1 to 3 by decisions 4 to 8 here; 4: a page's value is no move; 5 and 6: giving shares nothing and a task has no page to manage; 9 and 10 by 12 and 13 | 7, that such a bot can be given a task, and that its shares go with it; 8, on what a task is made from; 12, for pages and tasks alike. `page_only` stays, as a share a person makes |
| 0382 | the list of scopes gains `iam:task.read` and `iam:task.write` | all else |
| 0383 | a notice is an event of decision 13 | all else |
| 0393 | a seat's tasks are moved with no page shared | the seat and its sweep |
| 0395 | 7: the tasks, done tasks and notices of every organization are one Inbox and `listMyTasks`; 9, 13, 14 and 16: the task is no page; 12: the token's scopes gain the two of a task, for its own; 11: `iam:task.errand` beside `iam:document.errand` | 1 to 6, 8, 10, 15 and 17 to 20, and that each organization is read apart |
| 0422 | 5: a deletion does not lapse once a service was asked; 9: a service's rows go by its answer, and the cascade after it | all else |
| 0434 | 1 and 3, by decision 10; 4: no right on documents is asked | 2 |

A card points at no task's question any more, and `TaskAnswered` goes
with the old tables ([messaging.md](../messaging.md) §A bot's cards).

## Rejected alternatives

- **A schema or a database role for each service.** The list and its
  test find the same mistakes, and one program would hold both roles.
- **Emptying a task's title and text where one of its people could not
  read the page.** Everybody else would lose them, to keep them from one
  person who had no way to the task before either.
- **Twins for the forbids of folders, with the folder's tasks named.** A
  task moves with its people and not with a folder, and the list would
  be old the next day.
- **Freezing the old rows whole.** Rotation, erasing and taking a member
  out would fail on them.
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

- An organization's tasks are out of reach for the minutes of its move,
  and a page that is one cannot be given on, trashed or deleted.
- Somebody named in a task whose page they could not read is not in it
  after the move, and the task may be another's turn.
- A folder's forbid says nothing of a task made after the move. The text
  of a task is for who is in it, and what a folder keeps back stays in
  its documents.
- A task may be held for as long as its page is in the trash.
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
- Every service adds its steps and its declaration to an erasure, and
  one whose steps fail is erased by the declaration alone.

## Signs the decision was wrong

- The list of exceptions grows.
- `garam tasks status` lists pages after the move.
- Events are set aside, or the oldest that waits is older than a minute.
- The base has to end a service's erasing itself.
- The heads opened for the menu's number show in the time of a request.

## Errata

- **2027-01-01, decision 12.** The list of moves that make a row, "a
  task given, a question, an answer, a return and a finish", was wrong
  when written: it left out reopening. A reopened task goes back to its
  assignee as a task given does, and the assignee has a row of it.
