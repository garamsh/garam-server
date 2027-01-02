# ADR 0473: The managing routes take a bot's token as a session, who gives a right is asked for it with its owner under one lock, and one list answers the access log from both databases

> Status: accepted, built in part: of decision 3 that what is the owner's
> is asked with the permits left out, of decision 4 the evidence of a
> role a team or project is given, of a place in one and of a skill's
> text and switch, of a permit that names a place and of a machine's
> identity, of decisions 2, 6 and 17 the policy
> service's one transaction and its asking the writer, the bot and who
> asked, of decision 5 the policy service's deactivation, deletion, new
> version and rollback, the membership changes but a team's move and the
> purge, of decision 7 the number a relayed write names, the
> service's answer that it is behind and the platform's side, for
> members, teams, projects, invitations, clusters' declarations, bots'
> switches, connections, the trusted signers, apps, installations,
> instances, operators, seats, registered bots and skills, of decision 8
> the table of kept secrets and its two routes, which nothing keeps a
> secret in yet, of decisions 9 and 11 to 16 the access log,
> decision 10 and decision 18; garam-server's part of garam's ADR-0480;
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
> (decision 1 holds for every way a role is given), and ADR-0241 (which
> action changes, suspends and removes a member); decision 17 is amended
> by [ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
> (a run names who asked, for every operation)
> Date: 2026-12-28

garam's ADR-0480 decides that a bot manages its organization as a person
does, by permission alone, and never past what it and its owner hold. It
says which operations take a bot's token, which are a person's and why.
This record is how garam-server reads the caller and who asked an
organization's bot, judges a gift, divides the actions that opened
several things, holds the question and the write together, counts a
bot's changes, keeps a secret from a bot, and answers one access log.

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
- **One action opens several things**, so a right cannot be given
  narrowly:

  | Action | What it opens now |
  |---|---|
  | `iam:org.invite` | inviting, and changing, suspending and removing a member (`ActionMemberManage`) |
  | `iam:policy.attach` | a role link in a rule, a team's grant and its removal, and adding to a team that has one |
  | `iam:group.update`, `iam:project.update` | the name and place, and the `roles` it holds |
  | `iam:org.update` | the organization's settings, connections, the trust policy and plugins; and it is the evidence of an administrator's role |

  `iam:group.create`, `iam:group.delete`, `iam:group.member-add` and
  `-remove`, a project's likewise, and `iam:policy.create`, `.update`
  and `.delete` for guardrails, open one thing each.
- **garam finds the chat turn a cluster's bot is working on by itself**
  already: `askInBotChat` asks who wrote it, and refuses with
  `chat.no_turn` where there is none.
- **No request for a right in an organization exists.** What is asked
  for today is a connector, a secret and a held send, on a PC.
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
     grows by them only when the mark of outside content and the
     restricted task are built for a cluster (garam ADR-0480 decision
     20); until then the exchange refuses them to an instance.
   - **Where the organization is the owner, its side is tenant isolation
     alone** (ADR-0367), in a write and in the evidence of a role too:
     it holds no role, so one asked of it would refuse every such bot.
     The bot and who asked (decision 17) are asked for the role.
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
   | the same, where a `permit` names it | nothing more where the giver and its owner may already do what the permit gives, on what it gives it; `iam:permit.write` where that is not so or cannot be told, for a condition |
   | a machine's identity: an app's key, an instance's registration token, an operator's key or delegation | the same, of what that identity holds by a permit or a delegation in this organization |
   | a `permit`, and what writes one | `iam:permit.write` |
   | a skill's text or its switch | `iam:org.update`, beside `iam:bot.configure` |

   - **What a permit gives on everything inside an entity** is asked
     whether the giver may do it there by role, with permits left out:
     a role reaches all below where a permit of the giver may hold the
     entity alone. It cannot be told to be held where a role does not
     reach each thing below, as with a page, a task, a channel, a
     mailbox or another's bot, or where an active guardrail that is not
     on everybody may be on the giver or who asked. One request asks at
     most a thousand such questions, each once, and above that they
     cannot be told either.
   - A permit that names the team or project as a resource alone, with
     no condition reading the principal, gives a member nothing and is
     not counted. The refusal of a place for a permit carries
     `place.permit_named`.
   - Resuming a suspended member gives back the places they had and
     asks nothing of this table.
   - What names a team is read from the policy service in the same
     question, active policies alone. What the platform writes itself
     for a page's shares (`doc-`) is not counted: a page is shared by
     who manages it, to a team as it will be.
   - **The two rows on permits ask by the policies as they are**, a
     permit the giver holds among them, and for each action and scope of
     the permit. The rest of the table asks by role alone. An action no
     role gives a person who names no bot (`iam:bot.host`,
     `iam:bot.activate`, `iam:bot.watch`, `iam:bot.pc-host`,
     `iam:bot.tool-call`, `iam:bot.site-reach`, `iam:bot.secret-use`,
     `iam:message.send`) is asked as the administrator's role
     (`iam:org.update`), so that who runs machines and places bots today
     goes on.
   - **An app's key is judged by what the app holds here.** What another
     organization gave the app it gave to whoever looks after the app,
     and no one here can be asked for it.
   - **A key a bot put in is kept with the bot and its owner, and goes
     with them.** `addAppKey` and `issueOperatorKey` write who added it.
     Where the bot is switched off, its registration or declaration ends
     or its owner leaves, garam withdraws those keys in that
     transaction, with a registration token and an invitation of the
     bot's that nobody has used. While the owner is suspended they are
     refused and not withdrawn. The console shows whose key it is.
   - **What is given later is asked of all of them later.** A seat's
     confirmed right keeps the bot's owner and who asked beside who
     confirmed (`bot_seat_roles.by_grn`), and each is asked when it is
     written.
   - An invitation is asked about when it is made, for a bot as for a
     person (ADR-0436 decision 4). One a bot made stands when the bot or
     its owner loses a right, as a person's does, until it is revoked.
   - A test goes through each operation that writes a row a principal
     stands in, or a key by which one signs in, by ADR-0392 decision 5's
     second test, and fails for one that does not call `giving`.
5. **A guardrail is not loosened by whom it is on.** The policy service
   judges it by evaluating the `forbid` in part, with the writer, the
   bot, its owner and who asked each as the principal and the action,
   the resource and the context left open. **It passes only where the
   `forbid` is certain not to match for each of them.** Else it asks
   for `iam:org.delete` by role. No name is looked for in a text: an
   `unless`, an attribute and a kind decide as they do in use.
   - It is asked at `deactivate`, `delete`, a new version and a
     rollback. A new version that only adds is judged alike; the service
     does not weigh one text against another.
   - **One that is on everybody is as today.** That is a `forbid` whose
     principal is open, or is all people, or all of the organization,
     and none of whose conditions reads the principal. One on all bots
     is on a bot and not on a person.
   - **Putting in, taking out and deleting are judged before and
     after.** `addGroupMember`, `removeGroupMember`, `deleteGroup`, a
     team's move, and `addProjectMember`, `removeProjectMember` and
     `deleteProject`: where a `forbid` that may match one of them now is
     certain not to match after, the same is asked. So a team that a
     guardrail leaves out is not entered to be free of it.
   - **Deleting an app, an installation or an instance does not delete a
     guardrail in passing.** The purge takes permits, and the `forbid`s
     whose principal is what is deleted. Any other that names it is
     judged as a deletion of that guardrail, on `iam:policy.delete` and
     by this decision, and is named in the refusal. Where the app's
     owner is another organization, it stays: it names a thing that is
     gone.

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
     open or a mark the question rests on is not carried yet, it lets go
     and asks again, three times at most, and answers `org.busy`.
   - The facts are the target's role, the team's place, its grants and
     the caller's own standing. One that differs from what the caller
     sent as read answers 409 with what is there now.
   - **It waits for the marks the question rests on and for no other**:
     the membership, teams, projects and role links of the caller, the
     owner, who asked and the target, and those of the team or project
     concerned.
     - A mark says why it was made, of a membership or of a page. A
       page's own marks, and those its sharing makes on the people, bots
       and teams it is shared with, are never waited for. So no member's
       work in Cowork holds up an administrator.
     - A mark that was set aside is not waited for either. What rests on
       it counts as a right nobody holds.
     - **Each organization has a number that grows by one with each mark
       of a membership**, new with this record. The generation of a mark
       is its thing's own, and one number for all would hold an
       organization up for another's.
   - **What takes a right away does not wait**: suspending, removing,
     taking out of a team or a project, taking back a grant, a link or a
     permit, switching a bot off, ending a registration, withdrawing a
     key. The caller's own standing is read from the platform's rows
     under the lock, and the write is done.
   - A write that is relayed to the service names that number, and the
     service answers at once that it is behind where it has not carried
     it. **It never waits**, so its lock and the platform's cannot hold
     each other up. So a membership that ended does not write a rule.
   - A tests' database fails a managing write whose transaction does not
     hold the lock, as that decision has it.

### Secrets

8. **An operation that answers a secret answers a bot none.**
   `kept_secrets` holds it, sealed under the organization's space key:
   the operation, what it is of, for whom, until when. The bot is
   answered the row's ID and the time.
   - `takeKeptSecret` answers it once and deletes the row in that
     transaction. It takes a session alone, of the bot's owner, or for
     an organization's bot of who asked. **Either is asked then whether
     they may still do the operation that made it**, and is refused
     where not. `listKeptSecrets` says
     what waits, without it.
   - It is gone after 24 hours, or when what it opens ends if that is
     sooner. The key or token itself stands and is issued anew.
   - `startConnection` for a bot answers no address to go to. The
     connection waits, and its owner, or for an organization's bot who
     asked, begins the outside sign-in with their session and
     finishes it with the same.

### The record

9. **`org_changes` is the platform's one table of what was changed**, a
   row for each managing write, written in its transaction, for a person
   and a bot.
   - A row holds: the organization; when; who acted, for a bot its
     owner, and for an organization's bot who asked; the session or
     instance; the operation; the kind of thing and its GRN, with a name
     where that is no sealed one; which fields, and for a role, a place,
     a state and a switch what it was before and after; how the turn
     began and whether it bore the mark of outside content; and which
     row undid it.
   - Of a person's own act the session it holds is what a line's sign-in
     and device are read from (decision 12).
   - **No secret, no e-mail address and no text** is in it: of an
     instruction, a description or a skill only that it changed. Erasing
     an account empties the names of that person in it.
   - The turn's two facts are in the assertion the hub or the connector
     signs, and garam puts them in the token. They are the place's word.
   - **The triggers of ADR-0201 write their rows here**, with the actor
     the transaction set; garam's own work sets that it is garam's.
     **Where none is set the row says "not known"**, is counted in a
     metric and is written with the change, which never fails for it. A
     tests' database alone fails it, by a setting, so that a way that
     forgot is found before a release.
   - **It takes the place of `audit_change_events`,
     `audit_connection_events`, `audit_skill_events` and
     `audit_bot_reach_changes` in two releases**, since the release
     before serves beside the new one and may be gone back to
     ([deployment-contract.md](../deployment-contract.md) "Version
     skew"):
     - **The first adds `org_changes` and keeps the four.** Its servers
       write and read the new table alone, `listChangeEvents` too, which
       answers as before. The database keeps the two in step: a row the
       earlier release writes to one of the four is carried over by a
       trigger, with nobody known where the old one names nobody, and a
       row of a kind the four hold is written to them as well. Each row
       has the other's ID, so none is carried back or twice. The
       triggers are there before what the four hold is copied.
     - **The next release** compares the two, carries over what is
       missing, stops where a row still differs, and then removes the
       four with their triggers.
     - **Going back from the first** needs no step: the four are
       complete, and the new table goes on being filled by the
       triggers. Its rows of the kinds the four lack are kept and are
       read again after the next upgrade. **Going back from the next**
       to the first needs none either, as the first's servers touch the
       four nowhere. To go back past the first, the migration down makes
       the four and fills them from `org_changes`, before the earlier
       servers start.
   - ADR-0392 decision 7's `audit_bot_changes` is this table and not one
     of its own. What it keeps beside a change, the replaced text and
     the turns in hand, stays apart as it says.
   - A denial and a rule's write stay the policy service's (ADR-0148).
     A write's record gains `actor`. A rule's write the platform makes
     as a part of a change is marked so.
10. **`undoOrgChange` does the reverse operation** of one line, by its
    own function and with all that it asks, the giving of a right back
    (decision 4) and a guardrail's loosening (decision 5) among it. So
    nobody gives by undoing what they could not give.
    - **`undoable` is true where three things hold when the list is
      read**: the operation has a reverse (garam ADR-0480 decision 16);
      the reader may do that reverse now, by the same questions, asked
      for a page's lines together; and what is there is the line's
      "after", with no later line that changed the same.
    - **The press asks the same again**, under the lock. Where it was
      changed since, it is refused with 409, with who changed it last
      and when, of a name the reader may read.
    - An undoing writes a line of its own, and each of the two names the
      other. **A line an undoing made is never undoable**, and neither
      is one that was undone.
    - **A rule's line is the policy service's, and is undone there.** A
      line's `id` says its source and the row's ID in it. For a rule the
      platform relays the ID to `UndoWrite`, which in one transaction
      compares the rule's default version and whether it is active with
      what the record says it became, sees that the rule has no later
      record, asks decisions 4 and 5, goes back and writes its record.
      `ListAccess` answers `undoable` of its own lines by the same
      function.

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
    bot, `askedBy` where it is an organization's, `kind`, `event` (the
    operation, or the action that was denied), `item` (GRN and name),
    `result`, `before` and `after`, `count` and `lastAt` for denials,
    how a bot's turn began, whether it bore the mark, `undoable`,
    `undoneBy` with who and when, and `undoes` with what that line was.
    - **`signIn` and `device` are answered on the reader's own lines and
      those of their own bots alone.** On another's they are left out,
      with no word that they were.
    - Names are read as they are now, and where the thing is gone the
      one the row holds. **A name is answered only where the reader may
      read the thing**: a page's as it is there, a team's and a
      project's as `readableEntries` does now. Otherwise the line says
      only the kind.
    - Text for the screen is the console's: the server answers no
      sentence.
13. **What it is asked by:**

    | Condition | Meaning |
    |---|---|
    | `who`, up to 20 GRNs | what each did. **A person's answers what their bots did for them too**, and what an organization's bot did as they asked, each line with its bot; a bot's answers that bot's alone |
    | `whoKind` | `person` or `bot`: with `who`, a person's own acts alone or their bots' alone; without, all people's or all bots' |
    | `kind`, several | members, teams, projects, rules, seats, bots, opened, skills, connectors, apps, clusters, products, organization, mail, and for denials documents, tasks and chat too, by the action |
    | `result` | `allowed` or `denied` |
    | `from`, `to` | the last 7 days where neither is given |
    | `q` | at least 2 characters: what is found of that name now, to 50 GRNs, as who or as item; and names the rows hold. **What the reader may not read is left out before the search**, so that a name cannot be found out by trying |
    | `automatic` | whether the lines are answered that nobody of the organization caused: a cluster's connector asking, garam's own upkeep. Left out where not given, and the first page says how many there are, to 1000 |

    A denial of an organization's bot has who asked as well, so it is
    found the same way: `ListAccess` keeps and answers `askers`.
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
      do not move the pages, a digest of the conditions, and the GRNs
      that `q` found, so that a new name in between leaves out no line.
      It is signed, and one that was altered or is sent with other
      conditions is refused. What was found is asked of the reader again
      at each page.
    - **A change stands once.** A rule's write that a change of the
      platform made is left out by its mark. One from before the mark is
      left out where it names no writer and has a reserved identifier.
    - An opening stands at `recorded_at`, when garam had it, and the
      line shows `opened_at` beside. A PC that reports late so adds to
      the top and to no page already read.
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

### Who asked, the actions apart and the bound

17. **For an organization's bot `manager` answers who asked too, and
    each question is asked of them besides** (garam ADR-0480 decision
    17). `partiesOf` gains them, so lists, the evidence of a role,
    `giving` and the write RPCs of the policy service, which take
    `askers` beside `writer` and `actor`, all have them. A test fails
    for a question of a managing route that leaves one out.
    - The connector sends with the call the turn or the task of the run
      it came from, by the run's own way to it (garam ADR-0480 decision
      12), and signs it in the assertion. garam takes it only where it
      handed that turn out to this bot, its lease holds and it has not
      ended, or the task is that bot's to do. None, or one that is over,
      is `bot.no_asker`.
    - Of a turn it is the message's sender. Of a task it is who asked
      for it and each writer of `task_changes` (ADR-0470) after the
      version last confirmed, a comment not among them; a `made` with no
      writer is one who may not. Of an automation it is its maker and
      who changed its words.
    - A task a bot gave keeps `asked_for`: the people behind the turn or
      task the bot gave it from, written by garam as the task is made.
    - They are read at each request, so somebody suspended meanwhile
      stops the work. A page of a list asks for each.
    - Up to 20 people are behind a task. With more it asks to be
      confirmed.
    - The refusal `permission_denied` says of whom the action was
      missing: `bot`, `owner` or `asker`, and has the ID of the row
      of decision 19.
18. **The actions are divided, and what is stored keeps its meaning.**

    | Now | Apart |
    |---|---|
    | `iam:org.invite` | `iam:org.invitation-manage`, `iam:org.member-role`, `iam:org.member-suspend`, `iam:org.member-remove` |
    | `iam:policy.attach` | `iam:policy.link`, `iam:group.grant` |
    | `iam:group.update`, for `roles` | the same with `iam:group.grant`; without `roles` it is asked alone |
    | `iam:project.update`, for `roles` | the same with `iam:project.grant`; without `roles` it is asked alone |
    | `iam:org.update` | `iam:org.edit`, `iam:connection.manage`, `iam:trust-policy.manage`, `iam:plugin.manage` |

    - Adding to a team that holds a role asks `iam:group.member-add` and
      `iam:group.grant`. `roles` at a team's making asks
      `iam:group.grant` too.
    - Each part stands in the roles its action stands in, so the owner
      and the administrator hold what they held, and `role-worker` and
      the member gain none. The evidence of a role goes on asking the
      actions it asks (decision 4).
    - **A version of a policy stored before the division is asked by the
      action its operation asked then**, from one table of the
      operations that changed. So an `==`, an `in`, an "everything but"
      and a condition on the action all answer as they did, a guardrail
      as a permit. Its text is not rewritten. A version is before or
      after by a number the service writes with it.
    - **In a version stored since, the old name is a group of its
      parts.** An `==` of one is stored as `in`, so that a program of
      before that writes the old name gives and forbids what it did.
      The console offers the parts. `iam:group.update` and
      `iam:project.update` are no group: a permit of one written since
      does not open `roles`, and a guardrail on one still stops them. No
      part stands under two old names, or a rule that names one would
      open what only the other did.
    - One decision takes both kinds: any guardrail that matches in
      either forbids, and a permit in either permits. The reasons and
      the record name the part.
    - `checkPermissions` of an old name answers allow where every part
      is, and a token's scope with one holds its parts, both until no
      supported program sends it.
    - The parts join `Floor`, so no app requests one.
    - A test keeps a set of stored texts, every shape above among them,
      and compares the answer of each operation that changed, for each
      principal, before and after.
    - `iam:bot.register` opens seats and registrations together and is
      left: neither is among what is to be given apart.
19. **A request for a right is a row the Inbox shows** (garam ADR-0480
    decision 18). A refusal of a managing operation to a bot is kept for
    an hour as `refused_asks`: the operation and its body, sealed, who
    lacked what, and the turn or task.
    - `askForPermission` takes the bot's token, that ID and a line of
      the bot's words, and makes one `request` for each operation, thing
      and person. Those it goes to are the bot's owner where they may do
      it, and else who may, up to 20, by the question
      `listPermissionHolders` answers. A body that holds a secret is not
      kept, and such a request has no "once".
    - `answerPermissionRequest` takes a session alone and the digest of
      what was shown. "Once" runs the operation's own function as who
      presses, with all it asks. "Always" writes a permit of the one
      part on the one thing, or puts nothing and opens the console where
      the presser may not write a permit. The first answer stands, and
      garam tells who asked and begins the bot's turn.
    - It goes after 7 days, or when who asked may no longer talk with
      the bot.
20. **The bound is 30 in the last hour**, counted under the lock in
    `org_changes` for a `line` (ADR-0392 decision 8), apart from the
    count of its changes of other bots. An undoing and an operation a
    person's press runs do not count.
    - Past it the operation answers 202 `org.waiting` and does
      nothing. `bot_pauses` has one open row for a line, and the first
      makes one `request` of the Inbox: to the owner, or for an
      organization's bot to who asked for the turn, the task or the
      automation the call came from.
    - `resumeBotChanges` takes that person's session, writes that 30
      more are allowed from now, and begins the bot's turn where it
      stopped. Every later question is asked anew. Refusing it ends the
      row and leaves the bound. Whoever pressed is in the record.

## The order of the work

| | What | After |
|---|---|---|
| 1 | `org_changes` beside the four tables with its triggers (9, the first release), for people; `actor` on a policy write's record | this ADR |
| 2 | `ListAccess` in the policy service | this ADR |
| 3 | `listAccessLog`, which the console's screen waits for | 1, 2, its entry in `api/openapi.yaml` |
| 4 | the lock and the count, and the service's one transaction with `actor` and `askers` (6, 7) | this ADR |
| 5 | `giving` and the guardrail's rule, for people (3, 4, 5) | 4 |
| 6 | the actions apart (18) | this ADR |
| 7 | `kept_secrets` (8) | this ADR |
| 8 | `manager` with who asked (17), the bound (20), and the routes of the organization, members, teams, projects, rules and records | 1, 5, 6, 7, the contract's marks |
| 9 | the requests (19) | 8, the Inbox's rows of ADR-0467 |
| 10 | `undoOrgChange`, with `undoable` | 3, 5 |
| 11 | the mark of outside content and the restricted task for a cluster (garam ADR-0450) | its own work |
| 12 | the exchange signs these actions for a cluster's bot | 8, 11 |
| 13 | seats, skills, connectors, apps, operators, products and mail | 8 |
| 14 | the four old tables go (9, the next release) | 1 in a release |

**5 is done when integration tests show that what works today still
does**, each against the running policy service:
- an administrator makes a member an administrator, invites one, puts a
  person in a team that holds the administrator's role, gives a team
  that role, and takes each back;
- an administrator links the roles of member, worker and administrator,
  and makes, edits, stops and deletes a guardrail on everybody, on all
  people, and on a team they are not in;
- an owner does each of these, makes an owner, and loosens a guardrail
  that names them;
- a member who was permitted inviting alone invites a member;
- a seat's rights are confirmed and given by an administrator.

6 is done with decision 18's test. 1 to 7 are for people as they are,
share no table with the move of tasks (ADR-0467) and are begun at once.
1, 2 and 3 come first since a screen waits. In step 1 a log without a
bot's fields is complete, as no bot manages before step 8. Until step 10
`undoable` is false on every line. 4 to 9 are read by a security review
together before a bot's token opens a route in a release, and 11 and 12
before a cluster's bot has one.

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
  The maker is not whom it acts for: who asked is.
- **Holding a chat back from a bot that manages**, as ADR-0392 decision
  11 does, for want of knowing which turn a call came from. The run's
  own way to the connector and the turn garam handed out say it here,
  and most members would lose the bot.
- **Rewriting stored rules to the new names.** A rule its writer reads
  would change under them, and one with a condition on the action, or
  for everything but one, has no text that means the same.
- **Keeping the old names wide and only adding narrow ones beside
  them.** A guardrail on the old name would miss the new, and
  "everything but" would open it.
- **Showing the opening of bots to every reader of the log.** It would
  widen what `iam:audit.read` opens by a list for a screen.

## Consequences

- **A person is refused what they could do before** where decision 4 or
  5 asks for more. The answer says which role or action was missing. An
  administrator is refused these, and goes to an owner:
  - loosening a guardrail that is, or for a condition may be, on them,
    by its text, by joining or leaving a team or project, or by deleting
    one or an app;
  - putting somebody in a team or project that a permit names, where
    they may not do what it permits or that cannot be told, as an action
    of the owner's role. A page's own share is not counted (decision 4);
  - putting a key on an app, a token on an instance or a key or
    delegation on an operator that holds in this organization what they
    may not do.

  Whoever holds a single permit and no role is refused more: giving a
  role, or writing a permit.
- **Whoever may put people in a team may put themselves or their bot in
  it, and reads from then on what is shared with it**, a page closed to
  others among it. It is so for a person today and is not narrowed. The
  record shows the joining, and taking it back does not take back what
  was read.
- Some changes of the first days say that who made them is not known:
  those the earlier release wrote during the rollout.
- Managing writes in one organization go one after the other, and one
  may answer `org.busy`.
- A table is written with every change and never swept. Its rows are
  small and as many as an organization's changes.
- The access log shows what is recorded and nothing else: a page read,
  shared or edited, a repository changed and a secret used are in it
  only where garam refused them.
- Every decision reads two kinds of versions until the last rule from
  before the division is written anew.
- A task of many hands asks the policy service for each of them.
- The body of a refused call stays an hour, sealed, though nobody asks
  for it.
- The record's word on a bot's turn is the PC's or the cluster's. Who
  acted, for whom and what is garam's own.
- A bot that may read the access log reads the organization's e-mail
  addresses nowhere in it.

## Signs the decision was wrong

- `org.busy` is answered in ordinary work.
- Pages of the log are refused because one of the two databases did not
  answer, while the other had what was looked for.
- Lines appear in a page already read, more than now and then.
- A managing operation leaves no row, or the count of rows whose actor
  is not known grows after the rollout.
- A line says it can be undone and the press is refused, more than now
  and then.
- Administrators ask for a role above theirs to do what they did before.
- Rules written since the division name the old actions, so that nobody
  gives the parts.
- `bot.no_asker` is answered to work that a person did ask for.

## Errata

- 2026-12-28 — §Decision 11 says an opening is the chat or mailbox of a
  member's bot opened by its owner. `registered_bot_access_traces`
  holds openings by the owner and by a personal bot of the owner, and
  does not keep which bot. A line of a bot's opening says that a bot
  opened it, without a GRN, with the owner.
- 2026-12-28 — §Decision 12 says which names are answered and does not
  say it of a thing that is gone, of which no one can be asked, or of
  the names inside `before`, `after`, a place, a member and `undoes`.
  The same rule holds of all of them: a name is answered, and found by
  `q`, only where the reader may read the thing, and a thing that is
  gone is named only to a reader who may read every thing of its kind
  in the organization.
- 2027-01-01 — §Decision 9 says a rule's write the platform makes as
  part of a change is marked, and §Decision 15 that it is left out by
  its mark. The mark is the change's own number, the ID of its row of
  `org_changes`, and the record answers it, so a write whose change was
  never recorded can be found. A purge keeps it on the removals of
  rules under a reserved identifier alone: the removal of a rule a
  person wrote keeps its line.
- 2027-01-01 — §Decision 15 names an index of the actor. No read of
  `ListAccess` uses one, its conditions on who being met by any of
  three columns, so there is none.
- 2027-01-01 — §Decision 13 counts garam's own upkeep among what nobody
  of the organization caused. Of the policy service's records that is
  an operator's question alone: a write with no writer and no reserved
  identifier is an ordinary line.
- 2027-01-01 — §Decision 9 has the platform draw the number first and
  write it to the policy service and to its own row. Where the row is a
  table's trigger's, the server hands the drawn number to the trigger,
  which writes the row under it (`000260_org_change_number.up.sql`). A
  write that follows no row of its own keeps its line: an install's
  purge of an earlier incarnation's permits, and a role told to the
  policy service after its request ended. So does a write in an
  organization the row is not of. An uninstall that stops after its
  purge still writes its row, which does not say that it stopped, the
  contract having no field for that.
- 2027-01-02 — §Decision 10 has `undoable` true where the reader may do
  the reverse now. The platform asks the reverse's action, for a member
  above the member role an administrator's evidence and, of an owner,
  `iam:org.delete`, and whether an invitation is still pending. The
  press asks the rest, so a line offered may be refused. It leaves out
  what garam's ADR-0480 decision 16 lists or implies: a skill's version
  and switch, whose lines keep nothing of before, a team's move, and a
  first name or first contact, since an undoing takes no value off.
