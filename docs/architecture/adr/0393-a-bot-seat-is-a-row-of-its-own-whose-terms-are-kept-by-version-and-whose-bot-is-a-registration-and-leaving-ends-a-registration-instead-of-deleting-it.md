# ADR 0393: A bot seat is a row of its own whose terms are kept by version and whose bot is a registration, and leaving ends a registration instead of deleting it

> Status: accepted; that a bot's memory is its owner's alone (the start
> of decision 10) is built, and so are the seats' tables, steps and
> routes (decisions 1 to 10 and 12, and 13's refusal); not built is the
> 410 of decision 14; §Errata says where decisions 1 to 5, 7 to 10 and
> 12 to 14 were settled since;
> amends ADR-0251 decisions 3, 5 and 10, ADR-0276 and ADR-0309 decision
> 2, and ADR-0351 on who reads a bot's memory; amended by
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
> (decision 4: the organization's side of a seat takes a bot's token),
> not built, and by
> [ADR-0476](./0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
> (decisions 7 and 8: a registered bot's email stays the organization's,
> and a seat's forwarded address goes to its next bot), not built
> Date: 2026-12-22

The server's side of garam ADR-0394, which holds what the owner decided:
a seat for a member's bot that either side starts and both agree to.
This record decides what garam keeps, who may do each step, how rights
are confirmed, how what is registered today moves, and what an installed
0.1.0 desktop is answered. It carries the findings of a security review.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong
- Errata

## Context

- `registered_bots` is one row for the offer, the bot and its end, and
  its owner's membership is a foreign key that deletes it. A place that
  outlives its bot and its member has nowhere to be.
- A registered bot's GRN is what its rights, teams, mail, tasks and page
  shares are held by. Being a member of a team is one row,
  `group_members`, and it carries the team's roles (ADR-0363 decision
  6).
- `iam:bot.register` on the organization is asked of an administrator
  who approves, lists and ends registrations, and the owner holds it on
  their own bot by `role-bot-owner`
  ([ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)).
- The memory routes of a registered bot answer the bot and whoever the
  policy service allows `iam:bot.watch` on it (`memoryCall` in
  `platform/internal/api/cowork_bot.go`). The owner's role holds that,
  and an organization's permit can give it to others.
- The desktop of 0.1.0 reads each registration every 30 seconds, and
  deletes the bot from the PC on a 404 that carries a problem and on the
  state `ended`.
- In this record a seat's **job** is the name of what it does, and a
  **role** is IAM's, as in garam ADR-0394.

## Decision

1. **Six tables.** `bot_seats` holds the seat, `bot_seat_terms` its
   words by version, `bot_seat_requests` each request and application,
   `bot_seat_teams` the teams it is in, `bot_seat_rights` what the last
   bot was given, and `bot_seat_moves` what happened.
   - A seat has an identifier garam draws (one that is moved from a
     registration has that one's, decision 12), its organization, its
     state, its keeper, its introduction, its bot, the PC the bot runs
     on, the current version and the version the bot's owner accepted.
     Its address is `grn:<org>/iam/seat/<id>`, the seat's entry in the
     directory
     ([ADR-0394](./0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)),
     made with the seat and retired with it. The type joins `lib/grn`
     and no entity of the policy schema, so no policy can name a seat.
     The entry of a bot that fills a seat is the seat's, and a bot that
     has left one is answered for by the seat it was in.
   - A row of terms is a version's name, job and instructions, who wrote
     it, and when. It is never rewritten. The bounds are those of a
     bot's name and SOUL, and 128 characters for a job. Whether members
     may read the instructions while the seat is open is a column of the
     seat, and not of a version.
   - A request has an identifier, its seat, which side began it, the
     member, the version, the rights confirmed with it and by whom, and
     how it ended. One at most is live for a seat, by a partial unique
     index.
   - A move is who did what, when, on which version, request and bot. It
     holds no text.
   - An organization holds at most 1,000 seats. A member's bounds stay
     50 open and 200 in all, counted over registrations and live
     requests.
2. **The state is one column, and every step is one transaction** that
   takes the organization's lock first (`LockPages`) and then the seat's
   row. A step on a request names its identifier and the version its
   caller read. One that is over, or a version that is not current, is
   refused `bot_seat.changed`. A step the state does not allow is
   refused `bot_seat.state`. An acceptance sent again under the request
   it filled is answered as it was the first time, for the same PC
   alone.
3. **An acceptance fills the seat, and nothing else does.**
   - An approval ends the application and opens a request in its place,
     in one transaction, for the same member and version. The answer to
     both carries the live identifier, by which the desktop goes on.
   - `acceptBotSeat` names the PC, an identifier the desktop draws once
     and keeps, and a name for people to read. garam records it. It
     proves nothing: both PCs are their owner's, and the record is what
     keeps two of them from each making a bot. `moveBotSeat` changes it,
     by the owner alone.
   - The registration is made `active` then. Its GRN is drawn at that
     moment, `reg-` as now, or is the one the request carries (decision
     12). `registered_bots` loses the state `requested`. The
     registration names its seat, and its name and SOUL are the accepted
     version's. Nothing else that reads a registration changes.
4. **Who may do each step adds no action.**

   | Step | Asked |
   |---|---|
   | make, change, ask, take back, approve, decline an application, show instructions to members, change teams, delete | `iam:bot.register` on the organization |
   | apply; take one's own application back | membership; being its applicant |
   | accept, decline a request, accept or decline new terms, move to another PC | the caller is the member the request names, or whose bot fills it |
   | remove the bot | `iam:bot.register` on the bot, which an administrator and the owner hold |
   | list the seats with names, jobs, introductions, bots and AI | `iam:bot.read` on the organization |
   | read the instructions of a seat | `iam:bot.register` on the organization, or being the member its live request names or whose bot fills it; of an open seat, membership where the seat shows them to members |

   **Only `changeBotSeat` shows a seat's instructions to members, or
   stops showing them.** `createBotSeat` starts with them shown unless
   it says otherwise, and `applyForBotSeat` and the migration with them
   not shown. No change of the terms touches it, so an administrator's
   edit of what a member wrote shows nothing. A test edits such a text
   as an administrator, opens the seat, and has another member refused
   it. Being the one a request names is the request's own state, as
   being the one an invitation names is. It gives no right on anything
   else. Every step refuses a bot's token: a seat is agreed to by
   people. A suspended member takes no step.
   **A seat an application made is deleted with it**, where that is
   declined, taken back or ended by its member's leaving before the seat
   was ever filled: its terms, its request and its address. The moves
   stay, which hold no text.
5. **Rights are a list that gives nothing until an administrator
   confirms it and the bot is there.**
   - When a registration ends, what it was given is written to
     `bot_seat_rights` in the same transaction, before it is taken: the
     teams it was in, projects, what a team was given with it, role
     links, page shares other than those of a task alone, and the app
     connections whose allow list named it. A permit the organization
     wrote by hand that names the old bot is listed by its name as one
     to write again, and is not offered. Its switches over other bots
     are not listed. An administrator adds to the list and takes from
     it, for a first bot too.
   - `askForBotSeat` and `approveBotSeat` name the entries that are
     confirmed, and one that is not on the list, or that moved since it
     was read, is refused `bot_seat.changed`. The policy service is
     asked, before the lock, whether the administrator may give each, by
     the question its own route asks: that they hold the role they link,
     `document.manage` on the page, and so on. One they may not is
     refused by name.
   - At the acceptance they are asked again for the administrator who
     confirmed. What they may no longer give is left out, and the seat
     says which. The rest is written in the transaction that makes the
     registration, and role links by the feed from the confirmed rows,
     as a membership's are, so there is no moment at which the bot has
     more than was confirmed.
   - **The seat's teams are its own rows and carry no right.** A team's
     list of members and the directory show the seat. A row of
     `group_members` for the bot is written at the acceptance, for a
     confirmed team alone, and no decision reads `bot_seat_teams`. A
     test asks the policy service about a bot in a seat whose team was
     not confirmed, for each thing the team holds, and is denied.
   - **Changing the teams of a filled seat changes `bot_seat_teams`
     alone.** `changeBotSeat` neither gives the bot a row of
     `group_members` nor takes one, and so asks nothing about the team.
     A bot is put in a team, or out of it, by the team's own route and
     what that asks. The answer names each team the seat and its bot
     differ in.
   - The owner is the subject of every question about the bot, as now,
     so their rights are the ceiling.
6. **A member reads what waits on them across organizations by
   `listMyBotSeats`,** with the terms whole and, where they have a bot
   in the seat, the version they accepted. It is read with the Inbox.
   **It names each bot of theirs that was removed, as removed**, for as
   long as the registration is kept, so the desktop never has to take a
   missing one for an answer. A caller garam cannot tell about is
   answered an error and not a shorter list.
7. **A registration ends when its member leaves; it is not deleted.**
   The foreign key to `org_members` goes, and a trigger on a member's
   removal ends their registrations and live requests and opens their
   seats, with the move `left`. A removal holds the organization's lock
   already. What an end does already, taking the bot out of its teams
   and projects, clearing its switch and telling the policy service,
   happens on that path too. Deleting the person's account still deletes
   their rows, and the seat opens.
8. **What comes for an empty seat is kept for the seat.**
   - A message to the address of a seat with a bot is the bot's, as now.
     One to an empty seat is kept with the seat as its recipient and
     answered `waiting`, with the keeper's name. The sender may take it
     back while it waits. At the acceptance the waiting ones become the
     new bot's, in that transaction, each with a mark that it came while
     the seat was empty.
   - No route answers a waiting message's text to anybody but its
     sender. The keeper is answered how many, from whom and since when.
   - A task may name an empty seat. The page is shared with nobody for
     it, and the seat's list shows the task to those who may read the
     page.
   - **Open tasks are given to the new bot after the acceptance**, those
     that named the seat and those of its last bot. Each is a move by
     the administrator who confirmed the request, through the one
     function that gives a task (ADR-0381 decision 5), so that person's
     right to share the page is what is asked, and not that of the
     member who accepted. The worker that sweeps wakes does it page by
     page and resumes after a stop. A task that person may not share
     stays with the seat, and its giver has a notice.
   - The keeper is an administrator. Where they leave or are no longer
     one, the seat answers with the organization's owners until another
     is named.
9. **Deleting a seat gives its tasks back.** The registration ends, and
   the worker of decision 8 gives each open task to whoever gave it, as
   a move by the administrator who deleted the seat, with the reason. A
   giver who is gone leaves it with nobody, and it is listed as such.
   Waiting messages are deleted, and each sender has a notice. The
   address stays taken, and answers that the seat is gone and who to
   turn to.
10. **A registered bot's memory is answered to the bot and to the person
    its registration names.** The memory routes, and the page routes
    that reach a page of one, stop asking `iam:bot.watch`, so that no
    permit opens them, and refuse everybody else as if the page were not
    there. This ships first, alone.
    - The desktop brings the pages over with the bot's token, and then
      deletes them by `forgetMovedMemory`, which names the version of
      each page it has written. One that changed since is not deleted.
    - A registration that ended keeps its pages. `listMyBotMemories` and
      `deleteMyBotMemory` answer the person it names, a member still or
      not. An organization's deletion takes them with everything else,
      and a person's account takes its own.
    - Whose memory it is is kept apart from the registration, whose row
      may go: today a member who leaves takes it with them, and then
      nothing says whose the pages are. The seats' migration decides
      whether those of who left before can be given back.
    - New pages are refused `app.update_needed` once no supported
      desktop writes them.
11. **The AI is `ai` on a bot in every list a member reads**: an engine,
    a company and a model, the last two absent where not known, whether
    the place or the declaration says so, and when it was told.
    - A PC tells it by `setBotAI`, asked as `setBotIsolation` is
      (`iam:bot.pc-host` on the bot), and only where it changed. It is
      text to show, up to 64 and 128 characters, and no decision reads
      it. garam writes the time.
    - For a declared bot it is read from the live declaration: its
      engine, its model, and the company of the first model route it
      names, or of the engine where that calls one company alone
      (`harnessProviders`). Its time is the generation's.
    - It needs no seat.
12. **The migration fills the seats from what is registered.** In one
    transaction: an `active` registration gets a filled seat with one
    version a member wrote, its name, an empty job, its SOUL, accepted,
    its teams, and no PC until the desktop that has it says so by
    `moveBotSeat`; a `requested` one gets an applied seat, whose
    application carries its GRN; an `ended` one is left. The keeper is
    the administrator who approved, or an owner. No GRN, team, task or
    mail is rewritten. An application made to a server of before during
    the roll gets its seat by the same statement when the API next
    starts. A `requested` row stays, though nothing new reads it, until
    the release after.
    - **The seat of an active or a requested registration takes the
      registration's identifier without `reg-` as its own, and draws
      none.** The directory answers such a bot's address by that value
      while there is no table of seats (garam-server ADR-0394 decision
      14), so the address stays the same.
13. **The organization's chat takes no message to a registered bot.**
    `postChatMessage` refuses it with `chat.bot_takes_messages`, the
    list of whom to chat with leaves it out, and the bot's four chat
    routes go. A conversation there was stays readable. A group keeps
    such a bot as a member, for its roles, and hands it nothing.
14. **The old routes answer 410, the one that reads a registration
    first.**
    - **Where `getBotRegistration` answers `ended` or a 404 today, it
      answers 410, in a release of its own, before the tables above.** A
      `requested` and an `active` registration are answered 200 as now
      until the seats take the route's place: an administrator reads an
      application's SOUL by it in 0.1.0 (`OrgRegistration` in garam's
      `account/oversight.go`) and approves it, and a 410 to everything
      would end approvals.
    - The 410 has the reason `app.update_needed` and a detail. It
      carries `registration_state: "ended"` to a caller who may read the
      ended registration, and to nobody else. A policy's refusal and a
      registration that is not there are one answer, as they are now.
    - It is being built apart. A server of the release before it answers
      `ended` or a problem 404, a policy's refusal among them, and one
      is met while Pods are replaced (ADR-0178) and after a rollback. So
      the release with the seats needs that one on every server first,
      and becomes the oldest that may be rolled back to with it: the
      deployment notes say so.
    - All six leave the specification and their code with the seats. One
      handler outside it then answers them with status 410, the reason
      `app.update_needed` and a detail that says to update the app. It
      asks nothing and reads nothing, before a session or a policy is
      looked at, so no refusal comes in its place.
    - **No release from the first on may answer `getBotRegistration`
      with a 404 or an `ended`, nor, from the seats on, any of the six,
      while 0.1.0 is installed anywhere.** A test of the first calls it
      for a requested, an active, an ended and an unknown registration
      and with a policy that refuses, and holds the status, the detail
      and who is told of the end. A test of the second calls each of the
      six with a session, with none, and with one a policy refuses, and
      holds the status and the detail.
    - **The release is held until a 0.1.0 installed from its published
      package has been run against it** by garam ADR-0394 §What an
      installed 0.1.0 desktop meets.

## Rejected alternatives

- **More states on `registered_bots`.** A seat with no member has no
  owner, which every reader of that table expects, and the next bot
  would reuse the last one's GRN.
- **`Iam::Seat` as a resource with its own actions, or as a member of a
  team.** The owner asked for no new permission system, and the state
  already says who is waited on. In a team it would hold the team's
  roles with nobody in it.
- **Leaving the last bot's rows in place, turned off.** Every reader of
  a team, a share or an allow list would have to know the state of a
  seat, and the one that did not would give a right.
- **Confirming the rights after the bot is in the seat.** The bot would
  work without them, or with them for a moment before.
- **Keeping one identifier for an application and the request it
  becomes.** An acceptance would then name what the organization had not
  yet agreed to.
- **Rewriting every task in the transaction that fills the seat.** Each
  is a sealed page and a question to the policy service.
- **Keeping `iam:bot.watch` as what opens a memory, and refusing permits
  of it.** Each policy an organization writes would have to be read for
  it. The route names the person instead and asks no permission, so
  ADR-0351's rule that no permission reads ownership stands.
- **Checking a PC's AI by an attestation.** The PC is its owner's, and
  the owner decided it is the PC's word.
- **404 with no body for the old routes.** 0.1.0 would survive it, but
  one proxy or default handler that adds a problem body deletes bots.
- **An `active` answer for a bot that has left its seat, so 0.1.0 keeps
  running.** It would be a lie about a right that has ended.

## Consequences

- An ended registration of a member who left stays with its mail, where
  it was deleted before, until the organization or the person's account
  goes.
- An administrator reads by `bot_seat_moves` and `bot_seat_requests` who
  agreed to which text and confirmed which rights, and when.
- 0.1.0 does not learn that a bot was ended from the first release on,
  nor that one was approved from the seats on. Its owner updates to go
  on.
- A permit an organization wrote by hand for one bot is written again
  for the next.
- The switches of garam ADR-0393 are kept by the bot's GRN, so the next
  bot in a seat starts with all of them off.

## Signs the decision was wrong

- The worker of decision 8 leaves tasks behind that nobody is told of.
- The 410 handler still answers calls a year on.
- Administrators give each new bot a right by hand that the list did not
  have.
- Messages wait at empty seats for months.

## Errata

- 2026-12-23 — decision 4's table says who reads the instructions of a
  seat and leaves out who applied. An application opens nothing the
  seat does not show to members (garam ADR-0394 and its
  `api/openapi.yaml` §seat). Who applied reads them where the seat
  shows them to members or they wrote that version, is answered
  `instructionsHidden` otherwise, and reads them whole once they are
  asked, before they accept.
- 2026-12-23 — decision 13 lets the bot's four chat routes go, as if
  they served only a member's chat with it. garam ADR-0394 §Errata has
  what was settled: a bot on a cluster uses `postBotChatMessage` as now,
  a bot in a seat is refused it with a sentence that says to use
  `send_mail`, and the three routes that read are deprecated and go
  later. The refusal of `postChatMessage` stands.
- 2026-12-23 — decision 2 answers an acceptance sent again as it was the
  first time. It is answered with the seat as it is now, `removed` where
  the bot was taken out since, for the same PC and version alone.
- 2026-12-23 — decision 2 has a step name the request and the version
  its caller read. A step that has no request names what it changes as
  well: a removal and a deletion the bot, and a move to another PC the
  bot and the PC it moves from. One the seat does not have by then is
  `bot_seat.changed`, and a removal of a bot that left already changes
  nothing.
- 2026-12-23 — decision 10 left open whose the memory of a member who
  left before is. `bot_memory_owners` names the person of each bot's
  memory apart from the registration
  (`platform/migrations/000210_bot_seats.up.sql`), and the memory routes
  go by it. The migration fills it from the registrations and, for a bot
  whose registration went with its member, from the audit: each token
  drawn for such a bot and each message it sent was recorded with whom
  it acted for. Where the audit names nobody, or two, the pages stay and
  are answered to nobody. Deleting the person's account deletes the
  memory of their bots.
- 2026-12-23 — decision 12 gives an application made to a server of
  before its seat when the API next starts, and decision 3 has
  `registered_bots` lose the state `requested`. The six old operations
  answer beside the seats until the desktop and the console with the
  seats' screens are out (garam ADR-0394 §Errata), so triggers on
  `registered_bots` keep the seat of a registration in step with
  whatever those write, on this server or one it replaces, and nothing
  runs at start. `requested` stays as long as they do. An application
  the organization approved or whose terms it changed by its seat is
  revised and approved by the old ones no more.
- 2026-12-23 — decision 14 has the 410 of the old six come with the
  seats. It is turned on with those screens.
- 2026-12-23 — decision 7 counts what a member's leaving ends among what
  the removal's own transaction does. A registration is no longer held
  by a membership, so the two foreign keys that hold it are its
  organization's and its person's.
- 2026-12-23 — decision 1 bounds an organization's seats at 1,000 and
  does not say whether a member's application for a new seat is one. It
  is counted apart, 1,000 of them at most, and is a seat from its
  approval on, so members' applications leave the organization its
  seats. A move also tells a team the seat was put in or taken out of
  and a new keeper, and names it. A member's leaving names nobody, since
  the database is not told whether they left or were taken out.
- 2026-12-23 — decision 5 has the feed link the confirmed roles, as a
  membership's are. A link the feed writes is the platform's, which no
  administrator can take back, and names nobody who gave it. Each is
  written through the relay instead, as the administrator who confirmed
  it, so it is theirs to answer for and the organization's to take
  back. It is told once the acceptance is done, before the answer, and a
  sweep each minute tells what a stop left (`bot_seat_roles` in
  `platform/migrations/000211_bot_seat_rights.up.sql`). A bot
  may be in its seat for that long without a role that was confirmed,
  and never holds one that was not.
- 2026-12-23 — decision 5 writes the last bot's role links to
  `bot_seat_rights` in the transaction that ends the registration. The
  roles and the permits are the policy service's, which no transaction of
  garam's reads. They are read by `PoliciesNaming` when the list is first
  asked for, and are the entries `role` and `policy` from then on.
- 2026-12-23 — decision 5 does not say what becomes of an entry an
  administrator takes off the list while a request that names it waits.
  It leaves the request too, and the member who accepts gives nothing
  for it. A change of a seat's teams by somebody who may not read one of
  them keeps that one, as the answer they changed did not name it.
- 2026-12-23 — decision 8 marks each message that waited, and has a
  notice of what was not delivered. The mark is its date, which is older
  than the bot's registration. The notice, and one to the keeper, or to
  the owners where they left, when a member declines a request, is mail
  from the seat's address. garam ADR-0394 has no other field for it, so
  the reader cannot tell garam's words from a bot's but by the sender.
  It is to a person alone. What a member's bot wrote is told to its
  owner, while they are a member and not suspended, and what a bot of
  the organization's own wrote is told to nobody: a desktop of before
  the seats cannot read mail from a seat's address.
- 2026-12-23 — decision 13 refuses a message to a registered bot whole.
  A bot that runs on a cluster is written to as before; it is a member's
  bot, in a seat or registered without one, that takes messages alone.
- 2026-12-23 — decision 8 has the acceptance give what waited to the new
  bot. An approval by the operation of before fills a seat too, on this
  server or one it replaces, so a trigger on `bot_seats` gives it with
  whichever fills the seat. A bot that writes to an empty seat is asked
  `iam:message.send` of the organization, since who comes next is not
  known, and of each team the seat is in, and the action applies to an
  organization for that.
- 2026-12-24 — decisions 8 and 9 have the worker that sweeps wakes move
  a seat's open tasks. It is one of its own beside it, since a wake is
  taken once and a seat's tasks are gone on with. A trigger writes that
  they are due in the transaction that puts a bot in the seat, and the
  deletion of a seat writes it itself (`bot_seat_task_moves` in
  `platform/migrations/000212_bot_seat_tasks.up.sql`). The tasks are
  those given to the seat or to any bot that was in it, so that what one
  moving left the next takes up. Where an approval of before names no
  administrator, the seat's keeper moves them.
- 2026-12-24 — decision 8 has a task name an empty seat. One that names
  a filled seat goes to the bot in it, whichever write gives it, and a
  write that asked about the seat before a bot came or left asks again.
  A question on a task is asked of nobody at an empty seat.
- 2026-12-24 — decision 9 moves a task back in the name of who deleted
  the seat. Whether they may write its page is not asked, as the
  deletion is what takes the task from the seat. Whether they may share
  it is asked where its giver may not write it any more; where they may
  not, the task is with nobody, and its giver has a notice.
- 2026-12-24 — decision 8 gives a task's giver a notice where the task
  stays. A notice of Cowork is of a page its reader may open, and this
  one may be of a page they no longer may, so it is mail from the seat's
  address that names the pages by their identifiers alone. One moving
  sends one person one message, of all their tasks that stayed. The
  giver may be a bot, and its owner is told in its place while they are
  a member who is not suspended. Nothing is written to a bot from a
  seat's address.
- 2026-12-24 — decision 8 has a task stay where the bot may not have it.
  Which answers say so is one table (`taskEnds` in
  `platform/internal/api/seat_task.go`). A page that could not be moved
  for any other reason, such as storage that is full or a value that
  does not open, keeps back no other task of the seat. It is looked at
  again after a minute, and after twice as long each time, to an hour at
  most. At the thirtieth look, after about a day, it ends as one the bot
  may not have, and its giver has the notice, or who made the page where
  its task does not open. A database or a policy service that does not
  answer counts as no look.
- 2026-12-24 — decision 8 moves a task that somebody else may write to
  meanwhile. A move is refused where the task is given to anybody but
  the seat or a bot that was in it by then. The right to share is asked
  again of each page right before it is shared, as the pages are asked
  about together.
- 2026-12-24 — decision 8 has the seat's list show its tasks to those
  who may read their pages. garam's contract answers how many there are,
  to who may register bots, and no list of them.
- 2026-12-24 — the entry above has no list of a seat's tasks in garam's
  contract. `listBotSeatTasks` is in it since (garam ADR-0394 §Errata).
  It answers who may read the seat those tasks whose pages they may
  read, and tells nothing of the others: it gives no count, and its page
  token names the last task answered and is there only where another
  that they may read follows. The count stays that of every task.
  What they may read is asked by the pages' identifiers, before any page
  is opened.
