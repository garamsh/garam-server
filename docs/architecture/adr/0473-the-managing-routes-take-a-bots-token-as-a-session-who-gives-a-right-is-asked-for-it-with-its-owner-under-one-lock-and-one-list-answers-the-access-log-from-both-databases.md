# ADR 0473: The managing routes take a bot's token as a session, who gives a right is asked for it with its owner under one lock, and one list answers the access log from both databases

> Status: accepted, not built; garam-server's part of garam's ADR-0480;
> supersedes
> [ADR-0471](./0471-a-bots-read-of-its-organization-is-a-row-for-one-message-that-its-token-names-and-opens-two-reads-of-names-roles-and-teams.md)
> whole; amends
> [ADR-0201](./0201-garam-records-a-membership-change-in-the-change-itself-and-reads-send-and-change-events-through-two-routes-on-iam-audit-read.md)
> (a change event names who acted),
> [ADR-0382](./0382-a-clusters-bot-is-signed-a-token-for-garams-own-routes-by-the-issuers-identifier-and-a-listed-action-with-no-deployment-or-declared-service.md)
> (decision 2's list),
> [ADR-0392](./0392-each-of-a-bots-switches-is-a-row-garam-keeps-and-a-permit-it-writes-each-act-is-one-operation-asked-of-the-owner-and-the-bot-and-what-a-bot-gives-is-judged-under-one-lock.md)
> (decision 7's table),
> [ADR-0393](./0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
> (decision 4, that every step refuses a bot's token) and
> [ADR-0436](./0436-a-role-above-member-is-granted-and-touched-on-a-roles-own-authority-never-on-a-permits.md)
> (decision 1 holds for every way a role is given)
> Date: 2026-12-28

garam's ADR-0480 decides that a bot manages its organization as a person
does, by permission alone, and never past what it and its owner hold. It
says which operations take a bot's token, which are a person's and why.
This record is how garam-server reads the caller, judges a gift, holds
the question and the write together, keeps a secret from a bot, and
answers one access log.

## Contents
- Context
- Decision
- The order of the work
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

Read at `a705e2592a76d4613011948afcb5dc3f10b69957`.

- **Who is let in.** Every managing route reads its caller with
  `currentUser`, a person's session alone, and what does not manage with
  `actor`, which also takes a bot's delegated token, an errand's and a
  registered bot's own credential. The skill routes read `actor` and
  then refuse who is no person.
  - An errand's token reads as its owner, with a mark. A managing route
    moved to `actor` as it is would take an errand for the person.
  - The routes of a rule hand the policy service a writer's GRN and pass
    `authorizedCaller` by, so they would not ask for a bot's owner or
    read the token's scope.
- **What is asked by role alone.** No managing route decides by a role
  the platform reads itself: each asks the policy service for an action.
  Three do more. A role link asks that the writer holds the role; a
  `permit` asks `iam:permit.write` with the organization's permits left
  out, an app's installation among them, whose permits are written as
  who installs it; a role above member asks `iam:org.update` the same
  way (ADR-0436).
- **Where a right is given with less than it, by a person today:**

  | The way | What is asked now | What is missing |
  |---|---|---|
  | `putGroupGrant` | `iam:policy.attach` | the role that is granted |
  | `addGroupMember` | `iam:policy.attach` where `group_grants` has a row, and an administrator's evidence for `admin` | a role link or a permit written by hand that names the team; and the rows are read before the write and not with it |
  | `addProjectMember` | `iam:project.member-add` | what the project holds |
  | `createGroup`, `updateGroup`, `createProject`, `updateProject` with `roles` | the action on the team or project | each role in `roles` |
  | `applyOrgSkill` | `iam:bot.configure` | a role: the text instructs bots that may hold more than who applies |
  | `addBotSeatRight`, `approveBotSeat` | what each entry's own route asks | nothing of its own; it takes over the gaps above |
  | removing or deactivating a guardrail | `iam:policy.*` | whether it is on the one who lifts it |
  | `deleteOrg`, and touching an owner | `iam:org.delete` | that a permit does not give it |

- **The owner is left out of three questions.** `seat_right.go`'s
  `givable`, the write RPCs of the policy service and the role evidence
  each take one subject and no actor.
- **The question and the write are two steps.** The platform asks the
  policy service and then writes, and the service evaluates a writer and
  then stores. A right that is taken away in between does not stop the
  write. `updateOrgMember` alone compares the target's role with the one
  it was authorized on.
- **A record of who did what is in several places.** The policy service
  holds writes and denials, a denial with the bot. `audit_change_events`
  holds membership and names nobody. Connections, skills and where bots
  reach have a table each that no route reads. A team, a project, a
  grant, an installation or a key leaves none. The console reads three
  lists apart, with no condition to ask by.
- **A secret is answered once**, by `issueOperatorKey`,
  `createInvitation` without a mail, `createInstance` and
  `reissueInstanceRegistrationToken`.
- **An organization's bot has the organization as its owner**
  (ADR-0362), decided by tenant isolation alone (ADR-0367). ADR-0392
  rejected the bot's creator as its bound.

## Decision

### The caller

1. **One function reads who manages, `manager`, and every managing route
   calls it.** It answers a signed-in person, or a bot with its owner
   from a delegated token whose proof, session or instance and switch
   hold (ADR-0374 decision 2). It refuses, before anything else is read:
   an errand's token, a registered bot's own credential, a personal bot,
   and a bot of another organization than the path's.
   - `relayed` goes through it as well and hands the policy service the
     owner as writer and the bot as actor.
   - Two tests hold it. One reads `api/openapi.yaml`, where each
     operation says whose it is (garam ADR-0480 decision 4), and calls
     each managing route with every kind of credential. The other reads
     the code and fails on a managing route that calls `currentUser` or
     `actor`.
   - The operations that are a person's go on calling `currentUser`.
2. **Every question is asked of the owner and the bot**, by
   `partiesOf`, the role evidence, `givable` and the write RPCs alike.
   The token's scope must hold each action that is asked, those of
   decision 4 among them.
   - `iam:event.read` and `iam:mail.send` take a `Bot` as principal. No
     other action changes, and `role-worker` gains none, so a new bot
     manages nothing.
   - A bot's token carries any action that a managing operation asks,
     and never `iam:org.delete`. ADR-0382's list for a cluster's bot
     grows by them; the instance's connector asks for them for its
     bot's call alone, as for the others.
3. **What is the owner's is asked with the permits left out.**
   `iam:org.delete` is asked so by `deleteOrg`, its preview,
   `transferOrgOwnership` and whatever gives, takes or touches an
   owner, so a permit that names it gives nothing. A bot is refused to
   remove or suspend its own owner, as a person is themselves.

### Who gives, holds

4. **One function answers what a gift asks, `giving`, and each way of
   giving calls it**, for a person and a bot:

   | What is given | Asked, of the giver and its owner, by role alone |
   |---|---|
   | a role, in an organization, an invitation, a grant, a link, `roles` of a team or project, a seat's right | the evidence of that role: `iam:org.delete` for owner, `iam:org.update` for administrator and worker, `iam:org.read` for member |
   | a place in a team or project | the evidence of each role that it, those above it and the projects it stands in hold, by grant or by link |
   | the same, where a `permit` names it | `iam:permit.write`, unless the giver is in it already |
   | a `permit`, and what writes one | `iam:permit.write` |
   | a skill's text or its switch | `iam:org.update`, beside `iam:bot.configure` |

   - What names a team is read from the policy service in the same
     question, active policies alone. What the platform writes itself
     for a page's shares (`doc-`) is not counted: a page is shared by
     who manages it, to a team as it will be.
   - A test goes through each operation that writes a row a principal
     stands in, by ADR-0392 decision 5's second test, and fails for one
     that does not call `giving`.
5. **A guardrail is not loosened by whom it is on.** The policy service
   judges it, at `deactivate`, `delete`, a new version and a rollback of
   a `forbid`: the writer and the actor are looked for in the text, by
   themselves, by a team or project they are in at any depth, and by
   their kind. Found, it asks for `iam:org.delete` by role.
   `removeGroupMember` on oneself and `deleteGroup` ask the platform's
   same question of the `forbid`s that name the team. A new version that
   only adds to the text is judged alike; the service does not weigh
   one text against another.

### The question and the write

6. **The policy service decides and stores in one transaction.** Its
   write RPCs take `actor` beside `writer`. Under a lock for the
   organization, which its feed's writes take too, it reads what it
   decides from, decides decisions 4 and 5, and stores.
7. **The platform's managing writes take ADR-0392 decision 5's lock and
   count**, which is built here first:
   - Note the count of `org_policy_writes`, ask, take `LockPages` as the
     transaction's first act, read the count again, compare the facts
     the question rested on, write. Where the count moved, a write is
     open or a mark of the feed is not carried yet, it lets go and asks
     again, three times at most, and answers `org.busy`.
   - The facts are the target's role, the team's place, its grants and
     the caller's own standing. One that differs from what the caller
     sent as read answers 409 with what is there now.
   - A write that is relayed to the service names the last mark of the
     feed under that lock, and the service answers that it is behind
     until it holds it. So a membership that ended does not write a
     rule.
   - A tests' database fails a managing write whose transaction does not
     hold the lock, as that decision has it.

### Secrets

8. **An operation that answers a secret answers a bot none.**
   `kept_secrets` holds it, sealed under the organization's space key:
   the operation, what it is of, for whom, until when. The bot is
   answered the row's ID and the time.
   - `takeKeptSecret` answers it once and deletes the row in that
     transaction. It takes a session alone, of the bot's owner, or for
     an organization's bot of who may do the operation that made it,
     asked then. `listKeptSecrets` says what waits, without it.
   - It is gone after 24 hours, or when what it opens ends if that is
     sooner. The key or token itself stands and is issued anew.
   - `startConnection` for a bot answers no address to go to. The
     connection waits, and its owner, or for an organization's bot who
     may connect, begins the outside sign-in with their session and
     finishes it with the same.

### The record

9. **`org_changes` is the platform's one table of what was changed**, a
   row for each managing write, written in its transaction, for a person
   and a bot.
   - A row holds: the organization; when; who acted, and for a bot its
     owner; the session or instance; the operation; the kind of thing
     and its GRN, with a name where that is no sealed one; which fields,
     and for a role, a place, a state and a switch what it was before
     and after; how the turn began and whether it bore the mark of
     outside content; and which row undid it.
   - **No secret, no e-mail address and no text** is in it: of an
     instruction, a description or a skill only that it changed. Erasing
     an account empties the names of that person in it.
   - The turn's two facts are in the assertion the hub or the connector
     signs, and garam puts them in the token. They are the place's word.
   - **The triggers of ADR-0201 write their rows here**, with the actor
     the transaction set. A managing transaction that set none fails;
     garam's own work sets that it is garam's. `audit_change_events`,
     `audit_connection_events`, `audit_skill_events` and
     `audit_bot_reach_changes` are copied over once, with nobody named
     where nobody was, and go. `listChangeEvents` answers from the new
     table as before.
   - ADR-0392 decision 7's `audit_bot_changes` is this table and not one
     of its own. What it keeps beside a change, the replaced text and
     the turns in hand, stays apart as it says.
   - A denial and a rule's write stay the policy service's (ADR-0148).
     A write's record gains `actor`. A rule's write the platform makes
     as a part of a change is marked so.
10. **`undoOrgChange` does the reverse operation** of one row, by its
    own function and with all that it asks, the giving of a right back
    among it. It compares what is there with the row's "after", refuses
    where it moved, and writes a row that both name. `undoable` says for
    each row whether there is a reverse (garam ADR-0480 decision 16).

### One access log

11. **`listAccessLog` answers the console's screen**: one list, newest
    first, on `GET /v1/orgs/{org}/access-log`. The three lists there are
    stay for those who call them, and the console stops calling them.

    | A line comes from | What it is | Result |
    |---|---|---|
    | `org_changes` | everything that was changed, by the console, the apps or a bot: members and invitations, teams, projects, seats, registrations, skills, connectors, apps, clusters, products, settings, mail to all | allowed |
    | the policy service's writes | a rule made, renamed, given a version, rolled back, switched, deleted | allowed |
    | the policy service's denials | whatever was refused, an operation that manages or not; of the same within an hour one line with how many | denied |
    | `registered_bot_access_traces` | the chat or mailbox of a member's bot opened by its owner, as their PC reported | allowed |

    **Not in it**, with where it is:
    - A read that was allowed, a page read or edited, a message sent. No
      record says who read a page. A page's edits are in its versions,
      for who may open it, since an administrator may not. Sends stay
      `listSendEvents`.
    - A secret or a file used on a PC, which garam does not see.
    - A token issued to a bot, which is on that bot's own list
      (`listCredentialEvents`), and a rule tried without being stored,
      which stays in `listAuditRecords`.
12. **A line is one shape for all of them**: `id`, `at`, `who` (GRN,
    name and whether a person, a bot or garam), `owner` where `who` is a
    bot, `kind`, `event` (the operation, or the action that was denied),
    `item` (GRN and name), `result`, `before` and `after`, `count` and
    `lastAt` for denials, how a bot's turn began, whether it bore the
    mark, and `undoable` or by which line it was undone.
    - Names are read as they are now, and where the thing is gone the
      one the row holds. A page's name is answered only where the reader
      may read the page, and otherwise that it is a page.
    - Text for the screen is the console's: the server answers no
      sentence.
13. **What it is asked by:**

    | Condition | Meaning |
    |---|---|
    | `who`, up to 20 GRNs | what each did. **A person's answers what their bots did for them too**, each line with its bot; a bot's answers that bot's alone |
    | `whoKind` | `person` or `bot`: with `who`, a person's own acts alone or their bots' alone; without, all people's or all bots' |
    | `kind`, several | members, teams, projects, rules, seats, bots, opened, skills, connectors, apps, clusters, products, organization, mail, and for denials documents, tasks and chat too, by the action |
    | `result` | `allowed` or `denied` |
    | `from`, `to` | the last 7 days where neither is given |
    | `q` | at least 2 characters: what is found of that name now, to 50 GRNs, as who or as item; and names the rows hold |
    | `automatic` | whether the lines are answered that nobody of the organization caused: a cluster's connector asking, garam's own upkeep. Left out where not given, and the first page says how many there are, to 1000 |

    An organization's bot has the organization as its owner, so it is
    found by itself and under no person.
14. **It asks `iam:audit.read` on the organization, of a bot's owner and
    the bot too.** It is asked at each page.
    - The lines of `registered_bot_access_traces` ask `iam:bot.register`
      besides, which their own list asks now. Without it they are left
      out, and the answer says that this kind was. The owner and
      administrator roles hold both. A permit for `iam:audit.read` alone
      so does not open who looked into whose bot.
    - What `listOrgEvents` answers on `iam:event.read` of the
      organization's own changes is in `org_changes` and asks
      `iam:audit.read` here. A mail's subject is not in the log.
15. **A page is merged from the two databases by one position.** The
    order is `at`, then the source, then the row's ID, all descending.
    - The platform asks its two tables and the policy service at the
      same time, each for one line more than the page holds, before the
      position and with the same conditions. It merges them, cuts the
      page and answers the last line's position as the token. What was
      asked for and not shown is asked for again, so nothing is kept
      between pages.
    - The token holds `to` as the first page had it, so that new lines
      do not move the pages, and a digest of the conditions. One sent
      with others is refused.
    - A denial stands at the time it **first** occurred, which does not
      move while it is counted up. `lastAt` says until when.
    - The policy service gains `ListAccess` with the reader, the actor,
      the conditions and the position, and indexes of
      `(org_grn, first_at, id)` and of the subject and the actor before
      them. It decides `iam:audit.read` itself, as now.
    - **Where one of the two does not answer, the page is refused** with
      503. A list that silently lacks the denials reads as if there were
      none.
    - Each database stamps its own clock, so two lines within the
      difference may stand in the wrong order, and a write that commits
      after a page was read with an earlier time is seen when the list
      is read again.
    - A page has 50 lines and 100 at the most.
16. **How long a line is kept is not changed by the list.** What was
    changed is kept as long as the organization. A denial goes 90 days
    after it last occurred, and 10,000 are held, past which a day's line
    says how many were not (ADR-0148). An opening goes with its
    registration, 10,000 for a bot. The answer says since when denials
    are held, so that the screen does not show their absence as none.

## The order of the work

| | What | After |
|---|---|---|
| 1 | `org_changes` with its triggers, for people; `actor` on a policy write's record | this ADR |
| 2 | `ListAccess` in the policy service | this ADR |
| 3 | `listAccessLog`, which the console's screen waits for | 1, 2, its entry in `api/openapi.yaml` |
| 4 | the lock and the count, and the service's one transaction with `actor` (6, 7) | this ADR |
| 5 | `giving` and the guardrail's rule, for people (3, 4, 5) | 4 |
| 6 | `manager`, and the routes of the organization, members, teams, projects, rules and records | 1, 5, the contract's marks |
| 7 | `kept_secrets` | 6 |
| 8 | `undoOrgChange` | 1, 5 |
| 9 | seats, skills, connectors, apps, operators, products and mail | 6, 7 |

1 to 5 are for people as they are, share no table with the move of tasks
(ADR-0467) and are begun at once. 1, 2 and 3 come first since a screen
waits. In step 1 a log without a bot's fields is complete, as no bot
manages before step 6. 4 to 7 are read by a security review together
before a bot's token opens a route in a release.

## Rejected alternatives

- **Moving the managing routes to `actor`.** An errand would act as its
  owner, and a registered bot's old credential, which names no owner,
  would be asked about by itself.
- **A route of its own for bots beside each.** 173 more routes, whose
  answers and checks would come to differ.
- **Asking a gift's rule of bots alone.** The same way would stay open
  to a person.
- **One database for the policy service's record and the platform's.**
  ADR-0148 keeps a denial where it is decided, and a platform that is
  down would lose it.
- **Copying denials into the platform for the list.** Two copies with
  two ends of their keeping, and a denial seen late.
- **A position for each source in the token.** It says no more than the
  one position does, since the order is the same for all.
- **A union of the tables there are.** Seven of them in seven shapes,
  each with an index for each condition. A new one would be forgotten.
- **`who` answering a person's own acts alone.** Who asks what somebody
  did would miss what they had their bot do.
- **`who` answering a bot for its maker**, for an organization's bot.
  The maker is not whom it acts for.
- **Showing the opening of bots to every reader of the log.** It would
  widen what `iam:audit.read` opens by a list for a screen.

## Consequences

- **A person is refused what they could do before** where decision 4 or
  5 asks for more: an administrator is not, but for a role that only the
  owner holds and a guardrail that is on them. Whoever holds a single
  permit is. The answer says which role or action was missing.
- Managing writes in one organization go one after the other, and one
  may answer `org.busy`.
- A table is written with every change and never swept. Its rows are
  small and as many as an organization's changes.
- The console's drawing of the access log shows a page read, shared and
  edited, a repository changed and a secret used. Of these the log has
  only those that were refused by garam.
- The record's word on a bot's turn is the PC's or the cluster's. Who
  acted, for whom and what is garam's own.
- A bot that may read the access log reads the organization's e-mail
  addresses nowhere in it.

## Signs the decision was wrong

- `org.busy` is answered in ordinary work.
- Pages of the log are refused because one of the two databases did not
  answer, while the other had what was looked for.
- Lines appear in a page already read, more than now and then.
- A managing operation leaves no row, or one that names nobody.
- Administrators ask for a role above theirs to do what they did before.
