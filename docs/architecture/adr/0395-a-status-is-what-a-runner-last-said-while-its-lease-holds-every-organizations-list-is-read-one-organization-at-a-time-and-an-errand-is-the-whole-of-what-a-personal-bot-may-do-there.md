# ADR 0395: A status is what a runner last said while its lease holds, every organization's list is read one organization at a time, and an errand is the whole of what a personal bot may do there

> Status: accepted, not built; supersedes in part ADR-0278 (decision 1's
> report of one participant at a time) and ADR-0280 (its three
> statuses); adds to ADR-0374, to ADR-0381, and to ADR-0368, whose
> personal bot acts for no question here
> Date: 2026-12-23

The server's side of garam ADR-0398, which holds what the owner decided:
a menu whose upper part is every organization's, one mark for what a bot
is doing, and an **errand**, a task whose assignee has a bot of their
own do it.

## Context

- **`org_presence` has one row for a participant, written every 30 to
  45 seconds by each.** Its words are `online`, `away` and `offline`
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
     and in no organization's list.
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
   the bot and its name, a state, the device that holds it, how many
   runs it had, and when and why it ended. Its question and answer are
   sealed under the page's key.

   | State | Means | The task is |
   |---|---|---|
   | `waiting` | its PC has not taken it | `doing` |
   | `working` | its PC has | `doing` |
   | `asking` | the bot asked its owner | the owner's turn |
   | `stopped` | a run ended with nothing done, or 7 days passed | the owner's turn |
   | `over` | it was let go of, or the task went on | as the move left it |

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
    bot's token is refused here, whatever its scope.
    - The same ID, or the same bot while one is live, answers the one
      there is. Another bot takes its place only where the request names
      the errand it replaces, and is otherwise refused with
      `cowork.errand_live`. A unique index on live rows decides between
      two presses.
    - A person holds 50 live errands at most.
11. **`iam:document.errand` is asked of the person on the page**, when
    the errand is made and on every request under it. `role-owner`,
    `role-admin` and `role-member` hold it. An organization that does
    not want its pages sent to members' own AIs forbids it, on some
    pages or on all, and what is under way stops with the next request.
12. **The token names the errand, and the errand is the authority.** The
    exchange for a personal bot (ADR-0372) takes `errand`, only with
    garam's own audience and only the scopes `iam:document.read` and
    `iam:document.write`. The token is as every bot's: `sub` the owner,
    `act` the bot, bound to a key, 600 seconds at most. It carries the
    errand and the number of its run. On each request, after ADR-0374
    decision 2's checks, garam reads the row:
    - it is live, this run is its last, the session's device holds it,
      and `sub` is the task's assignee still;
    - the route is one of decision 13's, and the page is the task's,
      one beneath it, or one the owner let it read, for reading;
    - the policy service permits the route's action and
      `iam:document.errand` **to the person**, on that page.

    The bot is not named as an actor, since no organization holds an
    entity for it and none has given it anything. It has no right of its
    own that could be widened: what it may do is what the person may,
    cut to the row. A personal bot's token without an errand is refused
    in every organization, as now.
13. **The routes under an errand are a closed list**: reading the task,
    its moves, questions and comments; `progress`, `wait`, `return` and
    `finish`; asking its owner; reading and changing the pages of its
    set, making one beneath the task, and commenting there. `assign`,
    `reopen`, answering a question of the task, sharing, moving,
    deleting, search, contacts, chat, mail, products and connection
    tokens are refused with `insufficient_scope`.
    - `iam:document.manage` is never asked for it, so it shares nothing.
      A page it makes is under the task and is reached as the task is.
    - A page beneath the task counts by where it is at the request. One
      moved there by somebody else is within reach only while the owner
      may read it, as every page of the set.
14. **The bot asks its owner by the errand and by no move.** The
    question is ADR-0377's, with its buttons, its `by` is the bot, and
    the assignee alone answers. The errand is `asking` and the task is
    the owner's turn, with `next` untouched. The answer is one record,
    and the errand is `waiting` for its PC again.
    - One button of garam's own lets it read a page the question names.
      The owner must be able to read the page. It is a row of
      `cowork_errand_pages` and ends with the errand.
15. **Whatever ends an errand ends it in the transaction that did it.**
    A move by anybody that leaves the task with another assignee or
    done, `releaseTaskFromMyBot`, a bot switched off or deleted, a
    membership suspended or ended, the device's session revoked, and the
    page trashed each set `over` with its reason. The bot's next request
    is refused with `cowork.errand_over`, though its token has minutes
    left. A write that was committed before stays.
    - The locks are taken in the order the page's writes take them, so
      a write of the bot and the end of its errand are one after the
      other.
16. **One device holds an errand.** `takeMyErrand` sets the device and
    adds one to the run, where the row is `waiting` and the bot's record
    names that PC. A second device is refused. A PC that comes back
    after another run began holds an old number and writes nothing.
    - A PC whose lease ended keeps the errand. After 10 minutes without
      its runner a `working` errand is read as `stopped`, by the clock
      as a status is, and only the owner's press starts another run.
      garam starts none.
    - A PC hears of errands in the answer to its `reportMyRunner`, which
      says when `listMyErrands` has something new. A pick on a phone
      reaches a PC that is on within 30 seconds.
17. **A personal bot's record names its PC**, by the ID the PC drew
    (garam ADR-0398 decision 14): `personal_bots.pc`, given at
    `declarePersonalBot` and answered to its owner alone. A record
    without one takes it from the first PC that declares its name.
18. **What was done says who did it and for whom.** A move, a change of
    a page and a comment made under an errand hold the bot as their
    writer, the owner beside it and the errand's ID. A reader of the
    page is answered the bot's name as it was then, and its owner. The
    name is read from the errand's row, since a personal bot is in no
    organization's list, and stays when the bot is deleted.
    - The audit keeps an errand's making, its takings, its end with the
      reason, each page its owner let it read, and refused uses, with
      the owner and the device. No title and no word is in it.
19. **An organization's own bot does not take part.** A seat's or a
    cluster's bot is an assignee as it is now. No errand is made for it.

## What there is and what is new

| | Is there | Is new |
|---|---|---|
| Status | `internal/presence`, 90 seconds, `org_presence`, three reports | runners, `working`, the page in hand, the stream |
| Streams | `internal/watch`, `StreamCoworkLive`, `pg_notify` | one for an organization's status |
| Permission | `iam:presence.read`, `iam:presence.report`, `visible` in batches | asked of each entry |
| Every organization | four lists under `/v1/me` | `orgs`, reading each alone, `listMyChats` |
| Tasks | `lib/cowork`, `cowork_tasks`, sealed moves and questions | `cowork_errands`, `cowork_errand_pages` |
| Token | ADR-0372's exchange, ADR-0374's checks, the switch, the session | `errand`, its check |
| Policy | `document.read`, `document.write` | `document.errand` |
| Record | `personal_bots`, versions, audit | the PC, the owner beside a writer |

No migration number is taken here. Each is taken when its change is
written, after `dev` and the open pull requests are read.

## Rejected alternatives

- **`working` with an end the bot promises.** Nobody knows how long a
  run takes, and a wrong promise is a ring that turns for a dead bot.
- **The operator holding the lease for its bots.** See decision 6.
- **Status in memory with no table.** Several processes answer, and one
  that restarts would show everybody offline.
- **An `Iam::Bot` for a personal bot in the organization, with a
  permit for each errand.** The feed is a moment behind, and a right
  that is taken back would hold until it caught up. The row is read in
  the request.
- **A share of the page with the bot.** It outlives the errand, shows in
  the page's list of who reads it, and is not bound to a run.
- **A token that lives as long as the task.** Then taking it back needs
  a list of what was taken back.
- **The person's own token with the bot's name in a header.** Any
  holder could then act as the person everywhere.
- **An `ask` that names the assignee.** `next` would be the one who
  asks, and every reader of a task would need the exception.
- **A list that leaves out a failed organization in silence**, as the
  description of `listMyCoworkTasks` has it now. An empty Inbox would
  then say "nothing to do".
- **Failing the whole list.** That is what happens now.

## Consequences

- A status is at most 90 seconds wrong, on the side of a bot that
  stopped, and about 3 seconds behind for one that started.
- Two new things are in the way of every request of a bot on an errand:
  a row, and a second policy question.
- The list of every organization costs a policy call for each and not
  one for all. A person is in few.
- An organization sees the name of a member's personal bot, on what that
  bot wrote there.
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
- An errand's check is the slowest part of a bot's request.
