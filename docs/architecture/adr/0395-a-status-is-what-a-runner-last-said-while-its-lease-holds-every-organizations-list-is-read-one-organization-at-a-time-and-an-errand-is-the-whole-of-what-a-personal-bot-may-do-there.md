# ADR 0395: A status is what a runner last said while its lease holds, every organization's list is read one organization at a time, and an errand is the whole of what a personal bot may do there

> Status: accepted; supersedes in part ADR-0278 (decision 1's report of
> one participant at a time) and ADR-0280 (its three statuses); adds to ADR-0374, to
> ADR-0381, and to ADR-0368, whose personal bot acts for no question
> here; superseded in part by ADR-0396 (decision 3's one report for a
> process that hosts several bots); decisions 7, 9, 11, 13, 14 and 16
> superseded in part by
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (the task is no page, and the lists of tasks and notices are one
> Inbox; not built)
> Date: 2026-12-23

The server's side of garam ADR-0398, which holds what the owner decided:
a menu whose upper part is every organization's, one mark for what a bot
is doing, and an **errand**, a task whose assignee has a bot of their
own do it.

## Context

- **`org_presence` has one row for a participant, written every 30 to 45
  seconds by each.** Its words are `online`, `away` and `offline`
  (`platform/internal/presence`). Nothing says that a bot works.
- **A change that comes within 2 seconds of the last is accepted and
  dropped** (`MinChangeGap`). That was right where the next report came
  soon after, and would lose a state that is told once.
- **`listPresence` answers everybody and nothing pushes a change**, so a
  screen that wants to know asks for all of it again.
- **The Inbox of every organization is one read that fails as one.**
  `readable` in `cowork_task_list.go` asks the policy service of every
  page together, and `openTasks` opens one organization after another
  and gives up at the first that fails, as one whose key OpenBao does
  not unwrap does (ADR-0379). `MaxOpenTasks` is 2000 for the person and
  not for each organization, so one can crowd out the rest.
- **The chat is read one organization at a time.**
- **A personal bot is under no organization.** The exchange signs a
  token for one (ADR-0368), and the policy service, which holds no
  entity for it, refuses it as an actor in every organization.
- **A task's assignee cannot ask themselves** (`Task.Apply` answers
  `ErrTaskTo`), so a bot that stands in for the assignee has no move by
  which to ask them.

## Decision

### Status

1. **What runs a participant is a runner, and a runner holds a lease.**
   A runner is a device's session with its PC's bots, a browser's
   session, or a cluster bot's process. `presence_runners` keeps when
   each was last heard and the revision it holds. `presence_states`
   keeps a row for a participant and a runner: the organization,
   `online` or `working`, since when, and the page in hand where there
   is one.
   - **The status is read against garam's clock.** A row counts while
     its runner was heard within 90 seconds. Where several count,
     `working` is above `online`, and none is `offline`. No clock of a
     PC is read, and nothing has to be written for a status to end.
   - `away` is still taken from a browser and is told as it was.
2. **A PC tells the changes of all its bots in one request, and an empty
   one keeps its lease.** `reportMyRunner` (`PUT /v1/me/runner`) carries
   the revision the PC holds and the bots that changed, and answers the
   revision garam holds. Where the two differ the PC sends all of them,
   which replaces what garam had. So a lost request, a restart on either
   side and a restore heal by themselves within 30 seconds.
   - Of each bot garam asks what it asks now: a personal bot is the
     session's person's, and on a registered one they hold
     `iam:bot.pc-host`. One that fails is named in the answer and the
     rest is kept. A page in hand is kept only where it is of that bot's
     organization.
   - **A PC says of a registered bot what it does in that organization's
     workspace, and nothing of what it does for its owner.** The entry
     names the organization, and a personal bot's entry names none and
     is shown to its owner alone (decision 5).
   - The browser's `reportPresence` stays. The route for one registered
     bot stays for the installed desktops, as a runner of one.
   - `MinChangeGap` goes. Every change is kept, and it is the telling
     that is gathered (decision 4).
3. **A cluster's bot reports as it does, with `working` added**, under
   its execution fence (ADR-0280), and a process that hosts several
   reports them in one. It says `working` while a turn or a run is in
   its hand and does not wait for a person. A bot whose process is
   replaced loses its lease to the new epoch at once.
4. **A screen reads the list once and is then told what changes.**
   `streamPresence` (`GET /v1/orgs/{org}/presence/stream`, server-sent
   events) begins with the list and then sends the entries that changed,
   gathered for one second. A lease that ends is a change, which the
   process holding the stream works out from the earliest end it knows,
   with no sweep of the table. A word goes out every 30 seconds with
   nothing in it, so that a screen can tell silence from a cut.
   - A process follows an organization while somebody watches it, by one
     `pg_notify` that names the organization alone.
   - `listPresence` answers `working` to those who ask for it with
     `states=working`, and `online` in its place to the rest, since an
     installed client refuses a word it does not know.
5. **Who sees a status is decided as in ADR-0394 decision 4.**
   `iam:presence.read` on the organization, and beside it
   `iam:org.member-list` for a person and `iam:bot.read` for a bot. An
   entry that is refused is left out and not told of. The answers are
   asked when the stream opens and again every minute, in batches.
   - **The page in hand is given only to who may read it**, by
     `iam:document.read` on it. Its title is read with it. Anybody else
     learns that the bot works.
   - A personal bot's status is on `listPersonalBots`, for its owner,
     and in no organization's list. An errand's `working` is that
     errand's and is read on its task (decision 9).
   - What a person is doing is the tasks of theirs that are `doing` and
     that the reader may read. Nobody reports it.

### Volume, at a thousand bots

6. **The rule is that a bot at rest costs nothing.** The figures are
   worked out from the intervals above, and the size of the list was
   measured on a made-up list of 1,000 entries with identifiers of the
   form garam draws, one in five with a page.

   | | As it is | As decided |
   |---|---|---|
   | One PC with 1,000 bots, all at rest | 2,000 requests and writes a minute | 2 a minute |
   | 1,000 bots of a cluster, a process each, at rest | 2,000 a minute where each reports every 30 seconds | the same, one row each |
   | 200 of them starting or ending work in a minute, on a PC | not told | 30 requests at most, 200 rows |
   | A screen that opens | the whole list | the whole list: 123 KB, 26 KB with gzip |
   | A screen that stays open | the whole list each time it asks | about 160 bytes for a change |

   - A cluster's processes are the larger part and are not gathered: a
     lease that something else holds for a process would go on when the
     process hangs, which is what must not be shown.

### Every organization in one list

7. **A list of every organization is read one organization at a time,
   and says how each went.** It holds for `listMyCoworkTasks`,
   `listMyDoneCoworkTasks`, `listMyCoworkNotices`, `listMyOrgMail` and
   the new `listMyChats` (`GET /v1/me/chats`). Each organization has its
   own policy questions, its own opening of what is sealed, its own
   `MaxOpenTasks` and 2 seconds of its own. Eight are read at once.
   - The answer gains `orgs`, an entry for each organization the caller
     is an active member of, with `read`, `slow` or `unavailable`. Only
     where every one fails is the whole answer an error.
   - `org` reads one alone, which is what "Try again" does. The page
     token holds the place in each organization, so one that was missed
     is neither skipped nor repeated.
   - `counts` are of what was read.
   - An organization in which the caller holds no `iam:chat.read` has
     its chats left out and `read`. A refusal is an answer and no
     failure.
8. **An organization the caller is not in is never named.** `orgs`, the
   rows and the errors come from the caller's own active memberships,
   and one of somebody else's is answered as one that does not exist.
   - A row of `listMyChats` names its organization, the counterpart and
     the counterpart's teams there, those the caller may read. It does
     not say that the same person is in another row's organization, and
     no operation answers what somebody else is a member of.

### Errands

9. **An errand is a row, and one at most is live on a task.**
   `cowork_errands` holds an ID, the organization, the page, the owner,
   the bot, its name and its face as they were when it was picked, a
   state and since when, the PC and the device that hold it, how many
   runs it had, the key of the last and when that key was last heard,
   and when and why it ended. Its question and answer are sealed under
   the page's key.

   | State | Means | The task is |
   |---|---|---|
   | `waiting` | its PC has not taken it | `doing` |
   | `working` | its PC has | `doing` |
   | `asking` | the bot asked its owner, or handed back what it could not do | the owner's turn |
   | `stopped` | a run failed or was cut off, or it waited 7 days | the owner's turn |
   | `over` | it was let go of, or the task went on | as the move left it |

   - **`stopped` is live and `over` is not.** Out of `stopped` the
     owner's press starts another run, after a failure and after 7 days
     alike. Nothing leaves `over`.
   - **Who may not see a status is not told one here.** The task's
     answer carries `errand` with the bot's name and face, the owner and
     the state. Without `iam:presence.read` on the organization the
     state is `given` in the place of `waiting` and `working`. `since`
     is answered to the owner alone.

   `lib/cowork` holds these beside the task and answers the stage from
   both, so the desktop's personal Cowork and garam cannot differ. The
   task's five stored statuses stay.
10. **The assignee makes one from their own session.**
    `assignTaskToMyBot`
    (`PUT /v1/orgs/{org}/cowork/tasks/{page}/errand`) names the bot, an
    ID the client drew and the last move it saw. In one transaction
    garam checks that the caller is the assignee, that the bot is their
    personal bot and is on, and that the task is open, writes the row,
    and makes the assignee's `take` where the task was not begun. A
    bot's token is refused here, whatever its scope. The assignee is one
    who may write the page, asked whether a `take` is made or not, since
    the bot writes it for them; `restartMyErrand` asks the same.
    - The same ID, or the same bot while one is live, answers the one
      there is. **An ID that was used starts nothing again**, though its
      errand is over: it is answered with that errand as it stands. The
      rows are kept, so an old request sent once more finds its own.
    - `restartMyErrand` names the errand and the number of the run it
      follows. Where that is not the last run, or it is not `stopped`,
      the one there is is answered and nothing starts.
    - Another bot takes its place only where the request names the
      errand it replaces, and is otherwise refused with
      `cowork.errand_live`. A unique index on live rows decides between
      two presses.
    - A person holds 50 live errands at most.
11. **`iam:document.errand` is asked of the person on the page**, when
    the errand is made and on every request under it. `role-owner`,
    `role-admin` and `role-member` hold it. An organization that does
    not want its pages sent to members' own AIs forbids it, on some
    pages or on all, and what is under way stops with the next request.
    - **One switch in the organization's settings turns errands off**:
      `errands`, on by default, beside the Cowork's default role and
      changed by whoever may change that. It is read with the row on
      every request, so turning it off stops what is under way too, and
      no policy has to be written for it.
    - `getCoworkTask` and the lists say whether the caller may assign
      it: `mayErrand` is `yes`, `not_assignee`, `off` where the switch
      is, or `forbidden` where a policy is. The button is drawn from it,
      and a server that sends none has no errands and shows no button.
12. **The token names the errand, and the errand is the authority.** The
    exchange for a personal bot (ADR-0372) takes `errand`, only with
    garam's own audience and only the scopes `iam:document.read` and
    `iam:document.write`. The token is as every bot's: `sub` the owner,
    `act` the bot, bound to a key, 600 seconds at most. It carries the
    errand and the number of its run. On each request, after ADR-0374
    decision 2's checks, garam reads the row:
    - **its state is `working`**, read as decision 17 reads it, this run
      is its last, the session's device holds it, the token is bound to
      the key that took the run, and `sub` is the task's assignee still.
      In `waiting`, `asking`, `stopped` and `over` nothing is read and
      nothing is written;
    - the route is one of decision 13's, and the page is one decision 14
      lets it have;
    - the policy service permits the route's action and
      `iam:document.errand` **to the person**, on that page.

    The bot is not named as an actor, since no organization holds an
    entity for it and none has given it anything. It has no right of its
    own that could be widened: what it may do is what the person may,
    cut to the row. A personal bot's token without an errand is refused
    in every organization, as now.
13. **The routes under an errand are a closed list**: reading the task,
    its moves, questions and comments; `progress`, `wait`, `return` and
    `finish`; asking its owner and handing back to them; keeping the
    run; reading and changing the pages of its set, making one beneath
    the task, and commenting there. `assign`, `reopen`, answering a
    question of the task, sharing, moving, deleting, search, contacts,
    chat, mail, products and connection tokens are refused with
    `insufficient_scope`.
    - `iam:document.manage` is never asked for it, so it shares nothing.
      A page it makes is under the task and is reached as the task is.
14. **A page is read by itself only where every reader of the task's
    page may read it, and a write is made only where its readers may
    read all that was read.** garam decides both, and the PC neither.
    - **The set** is the task's page, the pages beneath it at the time
      of the request, and the pages the owner let it read. Each is also
      within the owner's own reach, as decision 12 asks.
    - **Readers are compared as what gives them reading**: a person, a
      guest, a team, the whole organization, the public link, on the
      page or above it, a share of one page counted for that page. A
      page covers another where each of the other's readers is covered:
      a person by a team they are in, anybody of the organization by the
      whole organization, a public link by a public link alone. So a
      page beneath the task that is shared more narrowly than the task
      is not read by itself, nor is any page without a public link where
      the task has one.
    - Where a policy of the organization's own permits or forbids
      `iam:document.read` by anything but these, the policy service is
      asked for each reader, 1,000 at most (`evaluationsPerCall`). Where
      there are more, or it does not answer, the page is not covered.
    - **What a conversation has read is kept**: `cowork_errand_reads`
      holds the pages, by the task, the bot and the number of the
      conversation. It is kept across errands, as the conversation on
      the PC is.
    - **At each write, in its transaction, the readers of the page
      written to must be covered by every page read**, as all of them
      stand then. A move and a comment are read by the readers of the
      task's page, and a page beneath it by its own. A share and an
      errand's write take the same lock on the page, so one is after the
      other. A page that was read and has since been deleted or narrowed
      covers fewer, and is asked about.
    - A page the owner let it read covers, beside its own readers, those
      the owner was shown at the press. So what is copied from it is
      written with no second question until somebody new can read the
      task.
    - **A write that fails this is refused** with
      `cowork.errand_readers` and the errand is `asking`. This covers
      what only the owner could read when it was read and others are
      about to. The owner is shown the new readers and the titles of the
      pages, and lets those readers have it, or starts over with a new
      conversation, whose list is empty. What the owner let is kept with
      the conversation and holds for the readers shown and nobody else.
    - `takeMyErrand` asks the same question of the task's page before a
      run and, where it fails, answers `fresh`: the PC begins a new
      conversation, and garam gives it the next number.
    - Somebody who joins a team that already read the task is a reader
      who was there. What was written before a page was shared further
      goes with the page, as anybody's words do.
    - garam cannot see that the PC kept no copy of the old conversation.
      The PC is the owner's, who could read all of it.
15. **The bot asks its owner by the errand and by no move.** The
    question is ADR-0377's, with its buttons, its `by` is the bot, and
    the assignee alone answers. The errand is `asking` and the task is
    the owner's turn, with `next` untouched. The answer is one record,
    and the errand is `waiting` for its PC again.
    - One button of garam's own lets it read a page the question names.
      It shows the page's title and who would come to read what is
      copied from it: the readers of the task who are not the page's.
      The owner must be able to read the page. It gives that page alone
      and none beneath it, for reading, is a row of
      `cowork_errand_pages`, and ends with the errand.
    - The title, and the readers of decision 14's question, are answered
      to the owner. Whoever else reads the task is told that the bot
      asked its owner to let it read a page.
    - A bot's question is a write, and decision 14 is asked of it first.
    - **`handBackToMyOwner` is the same row with no answer asked for**:
      what was done, what is left and why, written on the task by the
      bot. The errand is `asking`. The owner answers it as a question,
      which goes on, or lets the bot go, or finishes the task themself.
    - The PC asks by the same row when it holds a write that copies the
      bot's instructions or a skill (garam ADR-0398 decision 11). It
      sends the skill's name and the length and not the words, they are
      answered to the owner alone, and the owner's press lets that one
      write go.
16. **Whatever ends an errand ends it in the transaction that did it.**
    A move by anybody that leaves the task with another assignee or
    done, `releaseTaskFromMyBot`, a bot switched off or deleted, a
    membership suspended or ended, the device's session revoked, and the
    page trashed each set `over` with its reason. The bot's next request
    is refused with `cowork.errand_over`, though its token has minutes
    left. A write that was committed before stays.
    - The locks are taken in the order the page's writes take them, so a
      write of the bot and the end of its errand are one after the
      other.
17. **One device holds an errand.** `takeMyErrand` sets the device and
    the key of the run's tokens and adds one to the run, where the row
    is `waiting` and the bot's record names that PC. A second device is
    refused. A PC that comes back after another run began holds an old
    number and writes nothing.
    - **The 7 days are read here.** An errand that has been `waiting`
      for 7 days is not taken: it is `stopped`, and is read as that
      everywhere from that moment by the clock. They count from when it
      last began to wait. An answer, a page let read and a new start
      each begin them again, each being the owner's press. The bot's own
      question does not end by the clock.
    - **A run is kept by its own key and by nothing else.**
      `keepMyErrandRun` (`POST /v1/me/errands/{errand}/keep`) is called
      every 30 seconds while a run goes on, with the errand's token and
      a proof of the key that took it, and every request under the
      errand counts as one. `reportMyRunner` is the session's word for a
      PC's bots (decision 2) and keeps no run: an app that was started
      again still sends it and no longer has the key.
    - A `working` errand whose key was not heard for 10 minutes is read
      as `stopped`, by the clock as a status is, and only the owner's
      press starts another run. garam starts none.
    - **A PC that wakes up does not bring it back.** A keep and a
      request under the errand write `stopped`, before they are served,
      where the clock already says so, and are refused. No later word
      makes that run `working` again.
    - **The PC says how a run ended.** `endMyErrandRun`
      (`POST /v1/me/errands/{errand}/end`) names the number of the run
      and `failed` or `cut_off`, and sets `stopped` at once where that
      run is the last and `working`. It takes the session of the device
      that holds the errand and not the run's key, since a cut-off run
      has none left. It can end a run and nothing else. Said again, or
      of an older run, it changes nothing and is answered with the
      errand as it stands.
    - **An app that starts ends what it had.** `listMyErrands` answers
      the errands that are `working` on this device with the number of
      the run. Before it takes any, the app calls `endMyErrandRun` with
      `cut_off` for each whose key it does not hold, a take whose answer
      never came among them, and tries again until it is answered. Then
      `restartMyErrand` finds `stopped` and starts.
    - **A copy of a PC's whole disk is that PC to garam**: it has the
      session, its key and the PC's ID, and can take an errand that
      waits. It cannot write in a run it did not take, since the run is
      bound to a key that is held in memory and never stored (garam
      ADR-0374 decision 2). It can end the other's run, as the PC itself
      could. Revoking the session ends both.
    - A PC hears of errands in the answer to its `reportMyRunner`, which
      says when `listMyErrands` has something new. A pick on a phone
      reaches a PC that is on within 30 seconds.
18. **A personal bot's record names its PC**, by the ID the PC drew
    (garam ADR-0398 decision 15): `personal_bots.pc`, given at
    `declarePersonalBot` and answered to its owner alone. A record
    without one takes it from the first PC that declares its name.
    - **`deletePersonalBot` of a record that names a PC is refused with
      `bot.other_pc`** unless the request names that PC, and so is a
      declaration that would bind it. A desktop of before finds the
      record by its name and names no PC, so it no longer deletes
      another PC's. It then cannot declare its own bot of that name, and
      says so until it is updated. The owner's own deletion in My bots
      names the PC it read.
19. **What was done says who did it and for whom.** A move, a change of
    a page and a comment made under an errand hold the bot as their
    writer, the owner beside it and the errand's ID. A reader of the
    page is answered the bot's name and face as they were then, and its
    owner. They are read from the errand's row, since a personal bot is
    in no organization's list, and stay when the bot is deleted.
    - The audit keeps an errand's making, its takings, its end with the
      reason, each page its owner let it read, each time its owner let
      new readers have what was read, and refused uses, with the owner
      and the device. No title and no word is in it.
20. **An organization's own bot does not take part.** A seat's or a
    cluster's bot is an assignee as it is now. No errand is made for it.

## What there is and what is new

| | Is there | Is new |
|---|---|---|
| Status | `internal/presence`, 90 seconds, `org_presence`, three reports | runners, `working`, the page in hand, the stream |
| Streams | `internal/watch`, `StreamCoworkLive`, `pg_notify` | one for an organization's status |
| Permission | `iam:presence.read`, `iam:presence.report`, `visible` in batches | asked of each entry |
| Every organization | four lists under `/v1/me` | `orgs`, reading each alone, `listMyChats` |
| Tasks | `lib/cowork`, `cowork_tasks`, sealed moves and questions | `cowork_errands`, `cowork_errand_pages`, `cowork_errand_reads` |
| Token | ADR-0372's exchange, ADR-0374's checks, the switch, the session | `errand`, its check |
| Policy | `document.read`, `document.write` | `document.errand`, the organization's switch |
| Record | `personal_bots`, versions, audit | the PC, the owner beside a writer |

No migration number is taken here. Each is taken when its change is
written, after `dev` and the open pull requests are read.

## Rejected alternatives

- **`working` with an end the bot promises.** Nobody knows how long a
  run takes, and a wrong promise is a ring that turns for a dead bot.
- **The operator holding the lease for its bots.** See decision 6.
- **Status in memory with no table.** Several processes answer, and one
  that restarts would show everybody offline.
- **An `Iam::Bot` for a personal bot in the organization, with a permit
  for each errand.** The feed is a moment behind, and a right that is
  taken back would hold until it caught up. The row is read in the
  request.
- **Reading whatever the owner may read under the task.** The owner may
  read a page the task's other readers may not, and the result is theirs
  to read.
- **Checking the readers when a page is read and never again.** A task
  is shared further while the bot works, and what only the owner could
  read is then written to more.
- **Stopping the errand at every new share.** Most new readers may read
  all that was read.
- **A list of every reader by name.** A public link has none, and an
  organization of thousands would be counted at each write.
- **A policy as the only way to turn errands off.** Whoever wants them
  off would have to write one.
- **Keeping a run by the PC's word for its bots.** An app that was
  started again goes on sending it, and the errand stays `working` with
  nobody working and no way to start it again.
- **Storing the run's key, so that a restart goes on.** A copy of the
  disk could then write in the run.
- **Only the clock, with no word of a failure.** The owner would wait 10
  minutes to be told what the PC knew at once.
- **A share of the page with the bot.** It outlives the errand, shows in
  the page's list of who reads it, and is not bound to a run.
- **A token that lives as long as the task.** Then taking it back needs
  a list of what was taken back.
- **The person's own token with the bot's name in a header.** Any holder
  could then act as the person everywhere.
- **An `ask` that names the assignee.** `next` would be the one who
  asks, and every reader of a task would need the exception.
- **A list that leaves out a failed organization in silence**, as the
  description of `listMyCoworkTasks` has it now. An empty Inbox would
  then say "nothing to do".
- **Failing the whole list.** That is what happens now.

## Consequences

- A status is at most 90 seconds wrong, on the side of a bot that
  stopped, and about 3 seconds behind for one that started.
- Three new things are in the way of a bot's request on an errand: a
  row, a second policy question and, for a write, the readers of what it
  has read.
- The list of every organization costs a policy call for each and not
  one for all. A person is in few.
- An organization sees the name and the face of a member's personal bot,
  on what that bot wrote there.
- What a bot read is on a member's PC. garam can stop the next read and
  not take back the last.
- The forbid on `iam:document.errand` stops garam's own way. It does not
  stop a member copying a page they may read.
- A client that does not know `orgs` shows what it did, and shows a part
  as the whole. The desktop and the console take it in the release that
  shows the new menu.

## Signs the decision was wrong

- Bots are shown working after their process died, or offline while they
  answer.
- `streamPresence` sends more than the list would for an organization at
  its ordinary pace.
- One organization's failure still delays another's rows.
- Owners let bots read pages by habit, a dozen on a task.
- Most writes are refused for their readers.
- An errand's check is the slowest part of a bot's request.
