# ADR 0471: A bot's read of its organization is a row for one message that its token names, and opens two reads of names, roles and teams

> Status: superseded by
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md),
> never built
> Date: 2026-12-28

garam's ADR-0478 decides that a registered bot of a PC is given the
names, roles and teams of its organization, only in a turn that began
with words its owner typed in the app at that PC, where the owner turned
that on for the bot. This record is what garam-server keeps, signs and
refuses for it.

## Context

- **The exchange signs what a PC asks for.** A desktop's bot may ask for
  any action a bot may carry, and the policy service decides at use
  (ADR-0372 decision 7). The hub's tools and the PC's gateway ask by the
  same exchange, so a scope does not say which of them holds a token.
- **An errand's token names a row, and the row is the authority**
  (ADR-0395 decision 12): garam reads at each request whether the errand
  is at work, by the key that took it.
- **The routes that manage take a person's session alone**, and answer
  what a screen shows: more columns than the bot is to be given.
- **An allowed read is recorded nowhere.** The policy service records
  each denial and keeps it 90 days (ADR-0148).

## Decision

1. **The switch is a column of the bot's registration**, off at first.
   `setBotOrgRead` turns it on and off. It takes the session of the
   bot's owner and no bot's token, and records who changed it and when.
   Off ends the bot's open row at once.
2. **A read is a row of `bot_org_reads` for one message of the
   owner's**: its ID, the organization, the owner, the bot, the session
   and its key, the thumbprint of the read's own key, the PC's
   identifier of the message, when it began, when it ended and why. No
   word of the owner's is in it.
   - `beginBotOrgRead` makes it. It takes the desktop's own session and
     no bot's token, and names a registered bot of that person's in that
     organization, active and with the switch on. A bot in a seat is
     refused, and so is a session that said it has a bot without
     isolation and is not allowed (garam ADR-0451 decisions 28 to 31).
   - A message has one row and no second. A bot has one open at a time
     and 30 an hour.
   - `endBotOrgRead` ends it, which the hub calls as the turn ends. It
     is over 10 minutes after it began whatever happens.
   - The read's key is made for it alone. It is not the key of the bot's
     other tokens, and a row that names that one is refused.
3. **The exchange takes `org_read`, as it takes `errand`.** It answers
   only for garam's own audience, for a row that is open, of that owner,
   bot and session, bound to the row's key, and for the scopes of
   decision 4. The token carries the row and lives no longer than it.
4. **Two routes take it, made for it, and no other does:**

   | Operation | Answers | Asks |
   |---|---|---|
   | `findOrgPeopleOrTeams` | for at least 2 characters, at most 20 people or teams: the GRN and the name; of a person the role in the organization; of a team the one above it; and whether there are more | `iam:org.member-list` or `iam:group.read` |
   | `readOrgPersonOrTeam` | of a person, the roles and the teams; of a team, the one above it and at most 20 of its people, with how many there are | the same, and `iam:group.member-list` |

   - Their schemas have no column for an e-mail address, a description,
     a photo or a rule. A role that comes through a project is answered
     without the project. Of a bot in a team only the number is
     answered.
   - A name is cut to one line of 100 characters, with no control,
     direction or invisible character. Each row says whether another in
     the organization has the same name, by garam ADR-0478 decision 7's
     comparison, so that the hub asks the owner.
   - A row is answered 100 rows and 200 requests at the most.
   - Each reads, at each request: ADR-0374 decision 2's three switches,
     that the read's switch is on, that the row is open, that the
     route's organization is its own, and the action in the scope.
   - **A token that names no row is refused there, and one that names a
     row is refused everywhere else.** A test reads the specification
     and the routes, and fails for a route that manages, takes a bot's
     token and is not one of the two.
5. **The policy service is asked with the owner as subject and the bot
   as actor**, for the organization and again for each team a request
   would answer. What either may not read is left out and not counted.
6. **Each request is a row of `bot_org_read_requests`**: the read, when,
   the operation, `allowed` or `refused`, and the GRN of each row
   answered. A GRN that was asked for and not found, or is not one, is
   not written, here or in the policy service's denial, and neither is
   what was searched for: a bot writes both. It is written before the
   answer is given, and a read that cannot be recorded is refused.
   - Both tables' rows are removed 90 days after, as a denial is, or
     with their organization.
   - `listBotOrgReads` answers them to a person who holds
     `iam:audit.read`, and to no bot.
7. **The names are the contract.** `org_read` says what it opens, and
   the operations and tables say whose read it is.

## Rejected alternatives

- **An action of its own in the scope, and no row.** The PC's gateway
  could be set up to ask for it, and it would live its ten minutes with
  nothing to end it by.
- **Telling the hub's token by its proof key.** The hub and the gateway
  each make keys, and garam has seen neither before.
- **Opening the console's own reads to the token.** Their answers have
  columns the bot is not given, and a new one would reach it.
- **Leaving the bounds to the desktop.** garam could not say what a bot
  was given.
- **The switch on the PC.** garam would answer a read without knowing
  that the owner turned it on.
- **Recording a read alone, without its requests.** It would say that a
  bot read and not what.
- **Keeping the record as long as the organization.** A denial, which
  says more of a wrong, goes after 90 days.

## Consequences

- garam's word that the owner typed the message is the PC's. garam
  checks the session, the key, the switch, the owner, the bot and the
  rights, and not that a person typed.
- What was given is not taken back when a row ends or a right is lost.
  The record says what it was, for 90 days.
- An organization's administrators can see what a person's bot looked
  up. The app says so beside the switch.
- Access records and rules are opened to no bot's token.

## Signs the decision was wrong

- Reads end by the ten minutes and not by their turn.
- Many reads are refused at the 100 rows or the 200 requests.
- A route that manages takes a bot's token and is not one of the two.
