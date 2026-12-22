# ADR 0393: A bot seat is a row of its own whose terms are kept by version and whose bot is a registration, and leaving ends a registration instead of deleting it

> Status: accepted, not built; amends ADR-0251 decisions 3, 5 and 10,
> ADR-0276 and ADR-0309 decision 2
> Date: 2026-12-22

The server's side of garam ADR-0394, which holds what the owner decided:
a seat for a member's bot that either side starts and both agree to.
This record decides what garam keeps, who may do each step, how what is
registered today moves, and what an installed 0.1.0 desktop is answered.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- `registered_bots` is one row for the offer, the bot and its end, and
  its owner's membership is a foreign key that deletes it. A place that
  outlives its bot and its member has nowhere to be.
- A registered bot's GRN is what its rights, teams, mail, tasks and page
  shares are held by.
- `iam:bot.register` on the organization is asked of an administrator
  who approves, lists and ends registrations, and the owner holds it on
  their own bot by `role-bot-owner`
  ([ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)).
- The desktop of 0.1.0 reads each registration every 30 seconds, and
  deletes the bot from the PC on a 404 that carries a problem and on the
  state `ended`.

## Decision

1. **`bot_seats` holds the seat, `bot_seat_terms` its words by version,
   and `bot_seat_moves` what happened.**
   - A seat has an identifier garam draws, its organization, its state,
     the member it waits on or whose bot fills it, the bot, the current
     version and the version the bot's owner accepted.
   - A row of terms is a version's name, role and instructions, who
     wrote it and when. It is never rewritten. The bounds are those of a
     bot's name and SOUL, and 128 characters for a role.
   - A move is who did what, when, on which version and bot: made,
     asked, applied, approved, accepted, declined, taken back, terms
     changed, terms accepted, terms declined, removed, left, deleted. It
     holds no text.
   - An organization holds at most 1,000 seats. A member's bounds stay
     50 open and 200 in all, counted over registrations and the seats
     that wait on them.
2. **The state is one column, and every step is one transaction on the
   seat's row, locked.** A step names the version its caller read, and
   one that is not current is refused `bot_seat.changed`. A step the
   state does not allow is refused `bot_seat.state`. So an approval and
   an acceptance that cross end in one bot.
3. **Filling a seat makes an active registration.** The bot's GRN is
   drawn at that moment, `reg-` as now. `registered_bots` loses the
   state `requested`: a request is a seat's, and a registration is
   `active` or `ended`. The registration names its seat, and its name
   and SOUL are the accepted version's. Nothing else that reads a
   registration changes.
4. **Who may do each step adds no action.**

   | Step | Asked |
   |---|---|
   | make, change, ask, take back, approve, decline an application, delete | `iam:bot.register` on the organization |
   | apply | membership |
   | accept, decline a request, accept or decline new terms | the caller is the member the seat waits on, or whose bot fills it |
   | remove the bot | `iam:bot.register` on the bot, which an administrator and the owner hold |
   | list the seats with names, roles, bots and AI | `iam:bot.read` on the organization |
   | read the instructions of a seat | `iam:bot.register` on the organization, or being the member it waits on or whose bot fills it; of an open seat, membership |

   Being the one a seat waits on is the seat's own state, as being the
   one an invitation names is. It gives no right on anything else. Every
   step refuses a bot's token: a seat is agreed to by people. A
   suspended member takes no step.
5. **A member reads what waits on them across organizations by
   `listMyBotSeats`,** with the terms whole and, where they have a bot
   in the seat, the version they accepted. It is read with the Inbox,
   and it is the one answer the desktop follows its bots by.
6. **A registration ends when its member leaves; it is not deleted.**
   The foreign key to `org_members` goes, and a trigger on a member's
   removal ends their registrations and opens their seats, with the move
   `left`. What an end does already, taking the bot out of its teams and
   projects, clearing its switch and telling the policy service, happens
   on that path too. Deleting the person's account still deletes their
   rows, and the seat opens.
7. **The seat remembers the last bot, and its open tasks are given
   again.** When the seat is filled, each open task assigned to the last
   bot is given to the new one as a move by the person whose step filled
   the seat, through the one function that gives a task (ADR-0381
   decision 5). It is done after the answer, page by page, by the worker
   that sweeps wakes, and is resumed after a stop. A task that person
   may not share stays, and its giver has a notice. The seat answers how
   many are open.
8. **The AI is `ai` on a bot in every list a member reads**: an engine,
   a company and a model, the last two absent where not known, and
   whether the place or the declaration says so.
   - A PC tells it by `setBotAI`, asked as `setBotIsolation` is
     (`iam:bot.pc-host` on the bot), and only where it changed. It is
     text to show, up to 64 and 128 characters, and no decision reads
     it.
   - For a declared bot it is read from the live declaration: its
     engine, its model, and the company of the first model route it
     names, or of the engine where that calls one company alone
     (`harnessProviders`).
   - It needs no seat.
9. **The organization's chat takes no message to a registered bot.**
   `postChatMessage` refuses it with `chat.bot_takes_messages`, the list
   of whom to chat with leaves it out, and the bot's four chat routes
   go. A conversation there was stays readable. A group keeps such a bot
   as a member, for its roles, and hands it nothing.
10. **The old routes go, and answer 410.** The six operations of garam
    ADR-0394 decision 14 leave the specification and their code. One
    handler outside it answers their methods and paths with a problem of
    status 410, the reason `app.update_needed` and a detail that says to
    update the app. It reads nothing and asks nothing, so it says
    nothing of whether a bot exists. **No release may answer one of them
    404 or an `ended` while 0.1.0 is installed anywhere.** A test calls
    each and holds the status and the detail.
11. **The migration fills the seats from what is registered.** In one
    transaction: an `active` registration gets a filled seat with one
    version, its name, an empty role and its SOUL, accepted; a
    `requested` one gets an applied seat; an `ended` one is left. No
    GRN, team, task or mail is rewritten. The foreign key goes and the
    trigger of decision 6 comes in the same migration, which a server of
    the release before runs on unchanged. A `requested` row stays,
    though nothing new reads it, until the release after: that older
    server would answer 404 for it during the roll (ADR-0178). A request
    made to it meanwhile gets its seat by the same statement when the
    API next starts.

## Rejected alternatives

- **More states on `registered_bots`.** A seat with no member has no
  owner, which every reader of that table expects, and the next bot
  would reuse the last one's GRN.
- **`Iam::Seat` as a resource with its own actions.** The owner asked
  for no new permission system, and the state already says who is waited
  on.
- **Rewriting every task in the transaction that fills the seat.** Each
  is a sealed page and a question to the policy service.
- **Keeping the pages shared with the last bot for the next.** A share
  was given to one person's bot, and the next is another person's.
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
- An administrator reads by `bot_seat_moves` who agreed to which text
  and when.
- Two servers of different releases run side by side for minutes, and an
  application made to the old one is moved when the next API starts.
- The switches of garam ADR-0393 are kept by the bot's GRN, so the next
  bot in a seat starts with all of them off.

## Signs the decision was wrong

- The worker of decision 7 leaves tasks behind that nobody is told of.
- The 410 handler still answers calls a year on.
- Administrators ask to give the seat a role, which would say the seat
  should be a principal after all.
