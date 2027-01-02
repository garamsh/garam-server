# Audit

The record garam keeps of what it decided, held by garam rather than by
either party it decided between. Implemented by
`platform/internal/audit`, whose PostgreSQL writer is
`platform/internal/audit/postgres`.

**Send events, machine credential events, change events, app
connection events, app connection token events and connection call
events are the events built.** The policy service holds the
record of policy writes and denials
([ADR-0148](./adr/0148-the-policy-service-records-every-policy-write-and-every-denial-for-the-organization-it-concerns.md),
§The policy service's record). Send events and change events are read
through `listSendEvents` and `listChangeEvents` on `iam:audit.read`
([ADR-0201](./adr/0201-garam-records-a-membership-change-in-the-change-itself-and-reads-send-and-change-events-through-two-routes-on-iam-audit-read.md));
credential events through `listCredentialEvents`
([ADR-0114](./adr/0114-every-machine-credential-issuance-renewal-and-refusal-is-an-audit-event-read-on-the-subjects-own-read.md)).

| Type | Responsibility |
|------|----------------|
| `Send` | one message send as garam decided it: the two parties, the decision, and for an authorized send the message it stored — never a body |
| `Decision` | `authorized` or `refused` |
| `RecordedChange` | one change to who belongs to an organization: the subject, the change, and the role before and after — no actor (ADR-0201) |
| `Credential` | one issuance, renewal or refusal of a machine credential: the subject, the credential, the outcome, and for a certificate its serial and validity — never the credential |
| `connection.Event` | one change to an organization's app connection: connected, connected again, disconnected, its allow list changed, or a refused renewal that needs it connected again; the person who acted, none for garam's own renewal — never a token (garam ADR-0342), a row of `org_changes` written in the change's transaction; no route reads it yet |
| `connection.IssueEvent` | one access token a cluster's connector asked for for one of its workspaces, or a registered bot's PC asked for for that bot, and what it came to: issued, or refused as the Bot not placed on the record, a principal that is not its GRN, the allow list, no such connection, a connection to connect again, or garam unable to answer; the record, the Bot, the Sandbox and the connection, the record and the Sandbox empty for a PC — never the token (garam ADR-0344, ADR-0346, CTOK-5), a row of `audit_connection_tokens` written before the answer is given; no route reads it yet |
| a connection call event | one call a bot made of a connected service: the bot, the run, who asked for the run, the connection, the tool, whether it reads, who allowed it, the outcome and why — never an argument or a word of the service (ADR-0477), a row of `audit_connection_calls`, kept by a trigger on `connection_calls` for a call that writes and written with the answer for a read. A call refused because a rule blocks it, or because no person asked for the work, has a row too: one for each `requestId`, counted among the bot's calls a minute, past which none is written. No other refusal has one: a name the bot was not given is the bot's to make up, so it would fill the log. `listAccessLog` reads it |
| a skill event | one change to what an organization's bots are served of a skill: `applied`, `changed` (switched on or off, the teams and bots, or which version is in use) or `deleted`, with the page's ID, the version's number and when — no actor and none of the skill's text (garam ADR-0429), a row of `org_changes` written in the change's transaction; no route reads it yet |

## Current decisions

- **One event per send garam decides, written in the transaction of
  its outcome.** The messaging domain's store calls
  `postgres.RecordSend` inside the transaction that stores the message,
  stores garam's refusal of a crossing, or — for a policy's denial,
  which stores nothing — holds the event alone after the execution
  fence. A send whose outcome rolls back leaves no event, and a request
  refused before any decision writes none
  ([messaging.md](./messaging.md)).
- **No event carries a body.** `audit_send_events` has no column for
  one.
- **Kept until its tenants go.** No sweep reaches the table. Each
  party's organization is referenced; deleting one ends its reading, and
  the event goes with the last of the two
  ([ADR-0422](./adr/0422-an-organization-is-deleted-as-its-owner-was-shown-it-once-its-clusters-deleted-its-bots-and-what-others-hold-stays.md)
  decision 9). A party whose organization garam does not hold is
  referenced by nothing and still recorded.
- **The event is closed over its fields.** `Authorized` and `Refused`
  are the only constructors, so an authorized send without a message
  and a refused one with a message cannot be built. That is an
  invariant over the fields, which is why this aggregate keeps
  accessors where ADR-0069's data carriers do not.
- **No recorder interface for sends.** The send writer is a function
  over the caller's transaction, because no consumer holds it as an
  interface and no test substitutes it.
- **Credential events are recorded by the route that answered, after
  the outcome** (ADR-0114). The issuing stores are the operator and
  bot domains', and a refusal writes nothing to join, so the machine
  and browser listeners' handlers write the event through a port each
  declares, which `postgres.CredentialStore` implements. A write that
  fails is logged and the answer stands, so an issuance can go
  unrecorded and a recorded one always happened.
- **A credential event carries no secret material.**
  `audit_credential_events` has no column for a key, token, credential
  or certificate, and a refusal names its error kind and not its text.
- **A credential event is read on its subject's read.**
  `listCredentialEvents` answers one subject's events on
  `iam:operator.read` or `iam:bot.read`, which that subject's own
  reads already take.
- **Change events are written by triggers in the change itself**
  (ADR-0201). `orgs` and `org_members` carry `AFTER` triggers that
  write `org_changes` in the statement's transaction, so no
  path that adds, removes or re-roles a member can forget to record.
  A row names the organization, the subject, the change, the role
  before and after, and who made it; it goes with its organization,
  and a membership that goes with its organization writes none.
  `listChangeEvents` answers these rows without their actor.
- **Send and change events are read on `iam:audit.read`.**
  `listSendEvents` answers the sends naming the organization as sender
  or recipient and `listChangeEvents` its changes, newest first and
  paged like every list. The policy service decides the action,
  current, as for the audit records.

- **What garam's staff read is a line**
  ([ADR-0479](./adr/0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)).
  `staff_reads` has who, by the name they went by then, what, under which
  grant and when, and of a list how many it named. The database refuses
  to change or delete a line, but with its organization. `listAccessLog`
  answers it as the kind `staff`, with the name and not the account.
  Each staff route commits its line before the first byte of its answer,
  and where it cannot, nothing is answered
  ([organizations.md](./organizations.md)).

A message a bot posts by its delegated token records the owner it acted
for beside the sender in the send event (`owner_grn`,
[ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)).

## A bot acting on the browser-facing listener

**Unbuilt.**
[ADR-0123](./adr/0123-an-agent-calls-the-browser-api-and-the-cli-as-itself-authorized-by-its-own-policies.md)
lets a bot call the browser-facing listener as itself, and decides
that every record of it names the bot's GRN and never a person's:

- **Its token's mint is a credential event of its own kind**, beside
  `bot_access_token`, with the bot as subject and read on `iam:bot.read`
  like the bot's other events.
- **Every event the browser-facing listener writes names the
  authenticated principal as its actor**, so a bot's act is never
  recorded as a person's. A change event names no actor (ADR-0201),
  so a bot's act there is recorded by the request line, which names
  its GRN, and by its tokens' credential events.

**One table of what was changed is built for people; the list is not**
([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)).

- **`org_changes` holds a row for each managing write, in its
  transaction:** who acted, the operation or the event, the thing, the
  names of the fields sent that the contract's request has, and a role,
  a place, a state and a switch before and after. No secret, e-mail
  address or text is in it. It is kept as long as the organization. Of
  what a write deletes and inserts again, the plugin references and a
  seat's teams and rights, a row says what came and what went. What one
  request makes and takes back leaves no row.
- **A download of the company's data is a row, though it is a read**
  (`downloadOrgExport`), one for each, committed before the first byte.
  Preparing, canceling and deleting one are rows as every write is.
- **A bot's write names the bot and its owner**, by its credential and
  by its delegated token.
- **Erasing an account takes its person's names out of the rows.** A
  row of a bot they owned loses the bot's name, and a row of a change
  they made loses the sign-in it was made with. The GRNs stay.
- **The database writes the row.** `RecordChanges`
  (`platform/internal/api`) tells it the operation and the tables it
  changes, authentication names the caller, and
  `platform/internal/orgchange` sets both on the connection, where
  triggers read them. garam's own work sets that it is garam's. A
  write of a route that changes no table of the platform's is written
  by the handler. `TestRecordedOperations_DecidesEveryWriteOfAnOrganization`
  fails on a write of an organization that says neither that it is
  recorded nor why not.
- **A change whose actor no one set is written as not known** and does
  not fail for it. `garam_org_changes_unknown_actor_rows` counts them,
  without the rows carried from the four earlier tables. A database set with `garam.require_actor = on`, as a test's is,
  refuses the write.
- **The four earlier tables are kept in step for one release**
  (`000256_org_changes.up.sql`): servers write and read `org_changes`
  alone, a row the release before writes to one of the four is carried
  over, and a row of a kind the four hold is written to them as well.
- **`listAccessLog` answers the access log** (`platform/internal/accesslog`,
  `platform/internal/api`): these rows, the policy service's writes and
  denials, the openings of members' bots and the calls of connections
  (`audit_connection_calls`), newest first, by who,
  kind, result and period, a week where no period is asked. It asks
  `iam:audit.read`, and `iam:bot.register` for the openings.
  - **One order over two databases.** A line's place is its time, its
    source and its identifier there. A page asks each source for what
    follows the last line answered and merges them. Where a source that
    is asked does not answer, the whole page is refused as unavailable.
  - **The next page's token is sealed** under the organization's key and
    holds the place, the period the first page read, and what `q` found.
    It reads the question it was made for and no other.
  - **A name the reader may not read is neither answered nor found.**
    What `q` found is checked again on every page. A rule's own name is
    searched for a reader with `iam:policy.read` alone.
  - **The sign-in and the device** stand on the lines of the person
    reading alone.
  - **A call is a line of its bot**, of the kind `connectors`, placed by
    when its record was first written, so that it keeps its place while
    the call goes on. `who` takes the bot, who asked it, who registered
    it and who allowed it; `whoKind` `person` leaves calls out. A refusal
    by `result` is one a person denied or garam refused, and a waiting
    one a press canceled for a rule or for want of a person. `allowed`
    says no more than that it is no refusal: how the call stands is
    `call.state`. A search finds one by its bot, its people or its
    connection, not by its tool, and not by the name of a connection that
    was disconnected.
  - **Counted on the first page:** the lines nobody of the organization
    caused, which the list leaves out unless asked.
- **The console's Access log screen shows that list** and nothing it
  joins itself. An event is said in words from the operation or the
  action a line states, one it does not know by the line's kind.
- **A rule the platform writes is part of its change.** Where the
  platform writes or removes a rule for a change it records itself, the
  write carries that change's number, and the log shows the change
  alone. The number is that of the request's row, drawn before the row
  is written where the policy service is told first
  (`000260_org_change_number.up.sql`). It names a row of one
  organization's log, so only a write in that organization carries it,
  and only where the row stands or the platform writes it whatever
  becomes of the rest: an uninstall that stops after its purge records
  its line, and so does a bot hosting grant whose permit could not be
  activated. A removal keeps the number on rules under a reserved
  identifier alone, so a purge of what a person wrote keeps its own
  line. So does a rule taken in another organization or by a change that
  wrote no row, a rule an install's purge of an earlier incarnation
  takes, and a role told to the policy service after its request ended.
- **Undoing (`undoOrgChange`, ADR-0473 decision 10).** A person's own
  session, in a browser or an app that holds a key, with
  `iam:audit.read`. A rule's line is the policy service's `UndoWrite`.
  For a line of the platform's tables the reverse is asked through the
  route that makes it by hand, so all that route asks and refuses holds,
  and `000312_org_change_undo.up.sql` ties the two lines in the change's
  transaction, refusing what was already undone or changed since. Who
  left the organization since is a change of their role, their
  suspension and their places in teams and projects.
- **`undoable` is less than the press asks.** A line is offered where
  the reverse's own action is allowed, for a member above the member
  role with an administrator's evidence and, of an owner,
  `iam:org.delete`, and an invitation only while nobody took it. The
  press may still refuse: a grant a team holds, a role's evidence, a
  guardrail, or a thing since deleted.
- **Not undone:** a member removed, a thing deleted, a key or token
  issued, mail sent, an app installed or removed and a connection ended;
  and, though garam's ADR-0480 decision 16 lists or implies them, a
  skill's version and switch (the line keeps nothing of before), a
  team's move to another place, and the first name of a bot or first
  contact of a team (an undoing puts a value back and takes none off).
- **Decided, not built:** who asked a bot to make a change.

## The policy service's record

**Built in the policy service (#1785), read through the platform
(#1991).**
[ADR-0148](./adr/0148-the-policy-service-records-every-policy-write-and-every-denial-for-the-organization-it-concerns.md)
decides it. The platform's database holds none of it, and
`platform/internal/audit` is not where it goes:

- **Kept by the policy service, in its own database,** because every
  decision passes it.
- **Every write of a policy** (created, version added, activated,
  rolled back, renamed, deactivated, removed) is recorded in the
  transaction of the write and kept as long as its organization
  exists. The read takes the writes of one policy alone where asked
  ([ADR-0456](./adr/0456-the-policy-service-renames-and-stops-a-stored-policy-and-answers-several-actions-at-once.md)).
- **Every denial** is recorded and removed 90 days after its last
  occurrence. An allowed decision is not recorded, and neither is a
  denied probe: a question a caller states it asked to decide what to
  show, as in filtering a list. A question that does not say is an
  attempt and is recorded.
- **A record belongs to the organization of the resource decided on**
  and goes with it: the trigger `audit_org_deleted` deletes an
  organization's records when its `Iam::Org` entity's document becomes
  NULL, which the platform's policy feed sends when the organization
  is deleted. A denial for an organization the service does not hold
  is not recorded.
- **A record holds** when, the subject's GRN and the calling service,
  the action, the resource, the outcome and the ids of the policies in
  the reasons, and for a denial asked for a bot the bot's GRN as its
  actor (ADR-0367); a denial with an actor is a record apart from the
  same denial without one, and so is one of others who asked. It holds no policy text beyond an id and a
  version, no request context and no token.
- **A policy tried without being stored is recorded before it is
  answered** ([ADR-0430](./adr/0430-the-policy-service-tries-an-unstored-policy-with-its-own-decision-path-and-records-the-trial-apart-from-denials.md)),
  in `audit_trials` and not `audit_records`: who asked, what about and
  both decisions, without the text. It is no denial and counts as none.
  Identical trials of an hour collapse, an organization holds at most
  10,000, a new one past that taking the place of the oldest, and they
  go after 90 days or with the organization. A platform leaves out a
  record of a kind it does not know. Each action `TestPermissions`
  answers is one such record, both decisions today's where it was asked
  with no draft (ADR-0456). The console's Access log does not show a
  trial (ADR-0473 decision 11): it is read through the API alone.
- **Recording a denial does not decide it.** The answer stands when
  the record cannot be written, and the failure is logged and counted.
- **A caller denying in a loop is bounded.** Identical denials in an
  hour are one record with a count, an organization holds at most
  10,000 live denial records, and past that a per-day overflow record
  counts the denials not stored.
- **Read by an organization's owners and administrators** on
  `iam:audit.read`, through a read on the policy service's contract
  that the platform calls. A member and another organization's owner
  do not read it.
- **The platform relays the read and keeps nothing of it**
  ([ADR-0176](./adr/0176-the-platform-relays-the-policy-services-audit-record-to-the-console-and-the-cli.md)).
  `listAuditRecords` names the signed-in user as the reader, so the
  service decides the read, current, and its refusal is the answer.
  Records come newest first by their id and paged by the service's
  token. The console reads it on a rule's page, kept to that rule.
  `garam audit-records list` prints a table of the record's own
  columns; the policies and the next page's token are in `-o json`.
- **`ListAccess` reads the records as the access log asks for them**
  (ADR-0473 decisions 9, 13 and 15); no route calls it yet. It asks
  `iam:audit.read` of the reader and of the bot reading for them, and
  answers newest first by when a record began, below a position, under
  who, which kind of who, a name, the result, the actions and the
  period. A write that states the change of the platform's it is part
  of is no line of its own, and nor is one that states none, names no
  writer and has an identifier the platform writes under. A record with
  no bot whose subject is an operator is one nobody of the organization
  caused: left out unless asked for, and counted to 1,000. Any other
  write with no writer is an ordinary line. The names a record holds
  are answered as they were written; what a reader may not read is left
  out by the platform. A page read while a denial still waits for its
  record says denials are missing.
- **`ExportPolicies` and `ExportAuditRecords` answer an organization's
  whole, for the file of its data**
  ([organizations.md](./organizations.md), ADR-0479 decision 4): every
  version of every policy, and every write and denial kept, 100 at a
  time. They name no reader and evaluate nothing, since a read under a
  reader's rules leaves rows out and does not say so. The platform's own
  credential alone is answered. Trials are not in them.
- **What the platform did not record before its own record of changes
  began is not in the access log.** A team's and a project's role, a
  team's grant and a bot's links were written with no writer under an
  identifier the platform writes under, and left no change behind until
  `org_changes`; a page's share leaves none. `ListAuditRecords` holds
  those writes.
- **A write's record names the bot that made it** as its actor, and one
  that is part of a change of the platform's holds the change's number.
  A purge keeps the number on the removals of what the platform wrote
  alone, since it takes a rule whoever wrote it. A record of a write or
  a denial also holds who asked that bot, at most 20 people and bots,
  where the call names them. No caller names them yet.

## A person's own account

A password change is a row of `audit_account_events`: `password_changed`
where the person gave the current one, and `password_reset` where a
mailed code replaced it (garam ADR-0421). So are asking for the
account's deletion, `deletion_requested`, and taking it back,
`deletion_cancelled` (garam ADR-0420), and adding a way to sign in and
taking one off, `sign_in_added` and `sign_in_removed`, with the kind of
the way (garam ADR-0462). Erasing the
account deletes these rows and leaves one, `deleted`, by which an
account is erased again where a backup brings it back
([deployment-needs.md](./deployment-needs.md) §Restoring a backup). A
row is written in the transaction of the change: the account and what
changed, never a password or a verifier. It names no organization.
`GET /v1/me` tells the account's sign-ins of the last two for thirty
days, and no route reads the rest yet
([ADR-0378](./adr/0378-a-person-changes-their-own-password-from-a-browser-session-and-every-other-sign-in-ends.md)).

## Rationale

[ADR-0106](./adr/0106-every-message-send-is-recorded-as-an-audit-event-in-the-transaction-of-its-outcome-and-garam-stays-the-only-route.md)
records why garam stays the route every message takes rather than
handing delivery to the bots, why the event shares its outcome's
transaction and is the one write a domain makes in another's, and why
the record is kept until its tenant goes rather than for a window.
ADR-0148 records why decisions and policy changes are the policy
service's record and not the platform's, and why denials are kept for
a window and bounded where a send's record is not.
[ADR-0201](./adr/0201-garam-records-a-membership-change-in-the-change-itself-and-reads-send-and-change-events-through-two-routes-on-iam-audit-read.md)
records why a membership change is recorded by a trigger and not by
each domain's writer, and why it names no actor.
