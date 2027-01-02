# Organizations

The tenant hierarchy: the top-level tenant, what is grouped inside it,
and who belongs to one. Implemented by `platform/internal/org`.

**A `Group`'s and a `Project`'s `policies` are built in part.** Each
carries them as data and stores them, and nothing collects them into a
decision: a policy reaches a subject through an attachment the authz
engine owns (ADR-0008), not through this list.

**An organization is written with its automatic installations**
([ADR-0192](./adr/0192-every-system-that-connects-to-garam-is-an-app-installed-in-an-organization-and-each-running-copy-is-an-instance-with-its-own-key.md)):
`grn:<org>/iam/installation/codehub`, in the transaction that creates
the organization, and by migration `000097` for each that existed, with
the fixed policies its app record names. Deleting the
organization takes them by the cascade below. No member manages them: a
server command of the deployment revokes and re-issues one
([machine-identity.md](./machine-identity.md)).
Every other app is installed in an organization by its owner
([apps.md](./apps.md)).

**What a store writes and reads back is an exported field on the
aggregate**
([ADR-0069](./adr/0069-the-aggregates-are-data-carriers-so-the-driver-leaves-the-domain-package.md)),
which supersedes the accessor ADR-0051 chose. `Organization`, `Group`,
`Project`, `Membership` and `Invitation` carry exported fields, and the
store sits in `platform/internal/org/postgres/`, so `go list -deps` on
`platform/internal/org` reports no `jackc/pgx`. The rule that a Group or
Project member another org owns is refused stays in the domain as
`CheckMemberOrg`, which the store calls.

| Type | Responsibility |
|------|----------------|
| `Organization` | top-level tenant |
| `Group` | bundle of members addressed by GRN — a user or a bot (ADR-0014); the console calls it a team (ADR-0072) |
| `Project` | container for a unit of work |
| `Membership` | user in an org; carries a `Role` (`owner`, `admin`, `member`) |
| `Invitation` | single-use, expiring bearer token that admits a user into an org with a fixed role |
| `GroupGrant` | a team's role (`admin` or `member`) on its organization or one of its projects, one per resource (ADR-0363) |
| `AccessEntry` | one role a member holds, with its source (membership, team, project) and whether a bot holds it |

The `Store` interface covers CRUD on each plus membership, cascade
delete on `Organization`, and a count of what that delete would take
from this domain. Group and project listing is scoped to one
organization; group listing is scoped in both directions — the groups
of an org, and the groups of the org a member belongs to
(ADR-0008). A
project is listed by its organization alone. Orgs grow by invitation and
acceptance, not open signup.

**Built in part: a member's bot comes in by a seat**
([ADR-0393](./adr/0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)).
A seat is the organization's: a name, a job and instructions kept by
version, an address, teams, a keeper, and one member who is asked, has
applied, or whose bot fills it. An administrator asks or approves under
`iam:bot.register`, the member accepts on one PC, and that makes the
registration below. Changed terms wait for the bot's owner. Removing the
bot, or its owner's leaving, ends the registration and opens the seat.
The seat stays in its teams, which gives no right; what the last bot was
given is listed, and the next has of it what an administrator confirms
where they ask or approve. Messages and tasks for an empty seat wait at
it and go to the next bot with the open ones. The organization's chat
takes no message to a member's bot.

`platform/internal/seat` holds the seats: `After` is every step a seat
takes and what state it leaves it in, and `Store` is a transaction for
each, under the organization's lock, over the tables of
`platform/migrations/000210_bot_seats.up.sql`,
`000211_bot_seat_rights.up.sql` and `000212_bot_seat_tasks.up.sql`. The
routes are garam's `api/openapi.yaml` §seat, in
`platform/internal/api/seat*.go`:

- **What an answer shows is decided for its reader.** Instructions go to
  who may register bots, to who is asked and to the bot's owner, and to
  a member where the seat shows them. A live request goes to the first
  two, and a team to who may read it.
- **A right is given by who confirms it.** The routes ask the policy
  service whether they may give each when they confirm it, and again
  when the member accepts; what they no longer may is left out and named
  on the seat. A role is linked as that administrator's own policy, by
  the relay after the acceptance, and a sweep each minute tells what was
  not told.
- **Mail to an empty seat is its sender's until a bot comes.** Nobody
  else reads it, the seat says how many wait, and what fills the seat
  gives them to the bot, an approval of before too. A bot that writes to
  one is asked `iam:message.send` of the organization and of each of the
  seat's teams. A seat that is deleted sends each back.
- **A task may name an empty seat.** One that names a filled seat goes
  to the bot in it. A sweep every ten seconds (`MoveSeatTasks`) gives
  the open tasks of a seat to the bot that came, and those of a deleted
  seat back to who asked for them, or else to who is accountable. Each is
  an assignment as a person makes one, in the name of who confirmed the
  bot or deleted the seat, and asks no right of anybody
  ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
  decision 11). It goes on where it stopped, and a task that fails is
  looked at again for about a day and keeps back no other. One that may
  not go to the bot stays, and who asked for it has one message of all
  such tasks of theirs; a bot's owner has it in the bot's place. A seat's
  open tasks are listed to who may read each (`listBotSeatTasks`), which
  tells nothing of the others. An organization whose tasks are not moved
  has none on its seats.

Each registration has its seat, and the operations below, which write
none, are followed by triggers on `registered_bots` that keep it in step.
Until the screens for seats are out, what follows is how a bot is
registered.

**A registered personal bot is a SOUL its owner hands the organization
by a handshake, and nothing else of it crosses**
([ADR-0251](./adr/0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md)).
`platform/internal/registration` keeps it as a record of its own: not
a bot, which an operator provisions and ADR-0014 keeps out of the
members, and not a declaration. The record holds a name, its owner, a
state (`requested`, `active`, `ended`), its isolation (`isolated` or
`on_this_pc`, shown and never refusing), and the SOUL text with its
version. There is no representative and no desktop in it.
The owner requests (`requestBotRegistration`, `reviseBotSoul`) and an
administrator accepts (`approveBotRegistration`, naming the SOUL
version read). Only the owner offers a bot: an organization asks no
member to create one and invites no member to register one, and the
bot runs on its owner's PC ([garam ADR-0335](https://github.com/garamsh/garam/blob/630cecfaeb9b6ee520dee80031823327748cb7d6/docs/architecture/adr/0335-an-organization-asks-no-member-for-a-bot-and-an-owner-applies-to-register-their-own.md)). Accepting and listing every
registration ask `iam:bot.register` on the organization; reading the
active ones (`listRegisteredBots`) stays `iam:bot.read`. An owner holds
the bot-owner role on their bot from its request, so they read and end
the registration (`iam:bot.register` on the bot) and revise its SOUL,
set its isolation and issue its credential (`iam:bot.pc-host`)
([ADR-0351](./adr/0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)).
`listBotRegistrations` and `getBotRegistration` answer what that role
or the organization's `iam:bot.register` reaches. Where `getBotRegistration` has no
registration to answer, missing, refused or ended, it answers 410 and
never 404 or `ended`, on which the desktop of 0.1.0 deletes its bot;
only a caller who may read an ended registration is told it ended.
A bot on a member's PC is listed with a notice
that the PC's owner and their personal bot can open it. Either side
ends a registration (`endBotRegistration`): the state becomes `ended`
and the record and its mail stay. A member mails an active one with
`sendRegisteredBotMail`; any other state is refused. A bot of the
organization mails another by the same route under
`iam:message.send`, a bot declared on a cluster holds and answers mail
as a registered one does, and the answer to a bot is mail for it
([ADR-0388](./adr/0388-a-bot-mails-another-bot-of-its-organization-by-the-registered-bots-mail-routes-on-a-cluster-too-and-a-cluster-bots-token-may-comment.md)):
`Store.Send` and `Store.Reply`
(`platform/internal/registration/postgres/postgres.go`) check both
ends' organization with the function `bot_mail_org`
(`platform/migrations/000189_bot_mail_between_bots.up.sql`). Nothing wakes a
registered bot, and the owner cannot read its mailbox from garam.sh:
the bot reads, takes and answers its mail with a credential of its own
that the owner collects after acceptance, a later collection rotating it and being written to the trace
(`issueRegisteredBotCredential`, `listRegisteredBotMail`,
`takeRegisteredBotMail`, `replyRegisteredBotMail`, and the bot's chat
under §Chat), which every session
is refused on and which ends with the registration and with its
registrant
([ADR-0255](./adr/0255-a-registered-bot-reads-and-answers-its-mail-with-a-credential-of-its-own-and-the-organization-reads-who-opened-it.md)).
The desktop writes each time the owner or their personal bot opened the
bot's mailbox or chat (`recordRegisteredBotAccess`, with that
credential) and an administrator reads it (`listRegisteredBotAccess`,
`iam:bot.register`); the desktop's side is #2781. An organization asks no
person to create a bot, and no PC hosts an organization's bot: the
creation requests and the member-hosted supervisor of ADR-0257 and
ADR-0315 are removed, and migration 000146 drops their tables and
columns ([garam ADR-0335](https://github.com/garamsh/garam/blob/630cecfaeb9b6ee520dee80031823327748cb7d6/docs/architecture/adr/0335-an-organization-asks-no-member-for-a-bot-and-an-owner-applies-to-register-their-own.md)).
A member who leaves or is removed ends their registrations, and the
record and its mail stay (ADR-0393 decision 7).
garam's `api/openapi.yaml` §registration is authoritative for the
routes. The desktop's side is #2776.

**A registered bot is a principal of its organization of its own, and
the organization gives it roles, groups and the lead as it gives a
person** ([ADR-0309](./adr/0309-a-registered-bot-is-a-principal-of-its-organization-that-takes-roles-through-groups-and-projects-leads-as-a-person-does-and-is-shown-with-its-owner.md)).

- While active it is fed to the policy service as an `Iam::Bot` of the
  organization, never as its owner; `addGroupMember` and
  `addProjectMember` give it the roles a group or project carries. A
  team's roles and grants reach it only while its owner is in the
  same team ([ADR-0363](./adr/0363-a-team-is-a-principal-that-is-given-roles-from-its-own-page-a-member-sees-where-each-role-comes-from-and-a-directory-provisions-people-and-teams-by-scim.md)
  decision 6, [authz.md](./authz.md)).
- Ending the registration, and the owner's leaving, remove its group
  and project memberships in the same transaction
  (`platform/migrations/000139_registered_bot_principal.up.sql`);
  approval, end and a member's removal answer once the policy service
  holds the change.
- It leads as a product's manager or a process's owner, as a member
  does, and an end leaves either for an administrator to reassign.
- Work for it goes to its own mailbox; the organization wakes, creates
  and changes only its own bots.
- The console shows its owner beside it in the people directory and in
  a team's and a project's members, and its owner ends an active
  registration on garam.sh as on the desktop ([web-app.md](./web-app.md)).

**Members are changed by four operations and an organization always
keeps an owner** ([ADR-0241](./adr/0241-an-organization-changes-its-members-by-role-change-removal-leave-and-ownership-transfer-and-always-keeps-an-owner.md)).
`updateOrgMember`, `removeOrgMember`, `leaveOrg` and
`transferOrgOwnership` ask the actions an administrator and an owner
already hold: `iam:org.member-role`, `iam:org.member-suspend` or
`iam:org.member-remove` for a member, `iam:org.delete`
wherever an owner is granted, touched or handed the organization, and
membership alone to leave. A role above member is granted or touched on
`iam:org.update` besides, asked with the organization's permits left out
([ADR-0436](./adr/0436-a-role-above-member-is-granted-and-touched-on-a-roles-own-authority-never-on-a-permits.md)):
inviting to one, giving one, and changing, suspending, resuming or
removing whoever holds one, and adding a member to a team that holds an
`admin` grant. So a permit of an invitation or member action reaches members alone.
An invitation is asked about when it is made and not when
it is accepted. Removal takes the member's group and project
rows of the org with the membership, in one transaction. The store locks
the org row before it counts owners, so the last owner cannot be
demoted, removed or leave (409 `last_owner`) even when two owners try
together.

**An invitation's token is kept as its SHA-256 alone**
([ADR-0439](./adr/0439-an-invitations-token-is-kept-as-its-hash-alone.md)):
it is answered or mailed once, when the invitation is made.

**An invitation is spent once, by a claim taken before anything it
admits is created** (#1381). The claim is a conditional update on the
invitation's row, matching only one that is neither spent nor expired,
so of two concurrent uses one matches and the other creates nothing.
Accepting is one transaction: the claim and the membership commit
together, and a membership the user already holds rolls the claim
back. Registering creates an account in stores outside this domain,
so its claim stands alone: it sets `accepted_at` and leaves
`accepted_by` empty, since that column references a user who does
not exist yet. That claimed state reads as spent everywhere, the
preview included. The user, the credential and the membership follow,
and `accepted_by` is written last. A failure on the way deletes the
user, which takes the credential and the membership with it, and then
releases the claim. The release matches only the claim's own
`accepted_at`, so it undoes no other holder's claim. A registration
that dies while holding a claim leaves the invitation spent with
nobody named, which fails closed: an admin issues a new one. One that
dies after the user was created also leaves an account, possibly with
a password, and no membership. That account reaches no organization
until it creates one or accepts another invitation, and its username
stays taken. A registration may also present no invitation at all, and
then claims nothing and joins nothing
([ADR-0353](./adr/0353-anyone-registers-a-password-account-and-joining-an-organization-stays-by-invitation.md)):
organizations still grow by invitation alone.

**A mailed invitation admits only the account whose verified sign-in
address it was mailed to**
([ADR-0359](./adr/0359-garam-mails-an-invitation-through-one-smtp-port-keeps-only-hashes-of-addresses-and-admits-it-only-to-the-account-whose-verified-sign-in-address-it-is.md)).
Where garam has a mail service, `createInvitation` takes an `email`,
keeps only its SHA-256 on the invitation and mails the link, and the
answer carries no token: the mailbox alone holds it. Without a mail
service an address is refused 409 `mail_unconfigured`; a suppressed
address 409 `mail_suppressed` and an organization past 50 mails an
hour 429 `mail_rate_limited`, before anything is written; a mail the
service refuses deletes its invitation and answers 503 `mail_failed`.
Each way to sign in keeps the hash of the address it verified
(`user_sign_ins.address_hash`), and accepting a mailed invitation
compares them in the transaction that spends it, where any of them
admits it: an account verified only for others is refused 403
`invitation_other_account` and the invitation stays unspent. An
account with no verified address, a password account among them,
accepts it as a link; that binds nothing beyond the one invitation.
A permanent bounce or a complaint, reported by the mail service
through Amazon SNS, suppresses the address.

**A pending invitation is listed and revoked by an id that admits no
one**
([ADR-0136](./adr/0136-a-pending-invitation-is-listed-by-an-id-that-admits-no-one-and-revoking-deletes-it.md)).
The token is a bearer secret, so `listInvitations` answers each
invitation neither spent nor expired by its `id`, on `iam:org.invitation-manage`,
the action that issues it. Revoking deletes the row, matching only an
unspent one of the organization in the path, so a token answers as
unknown afterwards and a revocation and a use never both take effect.
A spent invitation is refused as `invitation_accepted`.

**A group or project holds no member another organization owns.** An
org-owned GRN names its organization in the organization segment
(ADR-0001), so the store refuses an add whose member names an
organization other than the group's or project's, and stores nothing.
A root-owned GRN — a user's — belongs to no organization and is
admitted, the line the removed attachment trigger drew (ADR-0008).
The check reads the two GRNs and no row, so no concurrent write can
slip past it. A remove is not refused: no such membership can be added
now, and one stored before the refusal existed stays removable.
garam's `api/openapi.yaml`'s `addGroupMember`, `addProjectMember`,
`removeGroupMember` and `removeProjectMember` descriptions state what a
caller is answered.

**A team is given a role on its own page, and a member's roles say
where they come from**
([ADR-0363](./adr/0363-a-team-is-a-principal-that-is-given-roles-from-its-own-page-a-member-sees-where-each-role-comes-from-and-a-directory-provisions-people-and-teams-by-scim.md)).
`putGroupGrant` stores a team's role on the organization or on one of
its projects (`group_grants`, one row per team and resource, replaced
by the next put), `deleteGroupGrant` removes it, and a `Group` carries
its grants. A resource of another organization is refused, and a
deleted team or project takes its grants with it. The platform writes
each grant to the policy service as a link ([authz.md](./authz.md)),
and a member added to or removed from the team holds or loses it as
soon as the team's membership is delivered. `getMemberAccess` reads,
in one query, every role a person or a bot holds in the organization:
the membership's, each grant and each own role of a team they are in,
and each project's own role, each with its source, and leaves out the
teams and projects the caller may not read. A registered bot's team
entry is `ownerNotInTeam`, and its project entry `ownerNotInProject`,
while its owner is not in that team or project, and every entry of a
suspended member, or of a bot whose owner is suspended, is
`suspended`. Adding a member to a
team that holds a grant asks `iam:group.grant` as well.

**A member whose account is being deleted is suspended until it is
gone** ([users.md](./users.md) §Deleting an account). `resumeOrgMember`
refuses them 409 `org.member_stays_suspended` and does not say why: to
an administrator they are a suspended member as any other. Suspending
them makes the suspension the administrator's, which is recorded as any
is and stays if the person keeps the account. An
organization is made with its owner in one transaction, so none is ever
without one.

**A change of who is in an organization, or of what they may do there,
holds the organization's lock** (`LockPages`), which its transaction
takes before any row
([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
decision 7): of a member, an invitation, a team, a project, a place in
one of them, and a grant; and of what its bots may do: a cluster's
declaration, before the instance's row, a bot's switch, an app connection
and its allow list, and the trusted signers; and of its machines: its
apps, installations, instances and operators, with the keys, registration
tokens and delegations a person gives or takes back; and of its seats,
with their lists, requests and applications, its registered bots, and
the skills its bots are given. So of two changes the second reads what
the first left. The tests' database refuses such a write by a
transaction that does not hold the lock.

**Such a change is held to what the policy service was asked about it**
(`internal/orgfence`, migration 000261, the same decision). The service
is asked before the lock is taken, so none is held over a call.
- Each organization has two numbers in `org_fences`. One grows with
  each write of a rule the service is asked for, before it is asked
  (`orgfence.Counted` around the relay). The other grows with each mark
  that says who is in what, and with a team's move, which the service
  is not told of. The marks of a declared bot (migration 000262), an
  operator, an installation and an instance (000263) are among them.
  `org_marks` keeps the number of each such mark, until a minute after
  it was carried. A page's marks are not in it.
- A request notes both before its first question. Under the lock it
  reads whether a rule was written since, or a mark was raised on who
  asks, a bot's owner, whom or what it is about, the teams and projects
  they are in or the teams above those. Where one was, it writes
  nothing and is run again from its beginning, after a short rest whose
  length varies, three times at most. Then it answers 409 `org.busy`.
  What limits how often something is asked for counts such a request
  once. `garam_org_fence_reruns_total` and `garam_org_fence_busy_total`
  count both.
- **A write after a request's first is held to who asks alone**, a bot's
  owner with it: its first may have changed the rest itself. Where they
  were changed since, or the write before is more than 50 seconds old,
  the request answers `org.busy` and is not run again, so what it wrote
  stands. A write that takes back what the request did is held to
  nothing.
- **What is run again for a key takes the lock by `orgfencepg.Holding`**,
  so that each run is held to the same. A test reads every package for
  one that does not.
- Before it asks it waits up to 5 seconds, and answers `org.busy` past
  them, while a rule is being written or a mark on one of those is not
  carried. A write of a rule whose answer never came, as one that was
  given up or cut off, is waited for until 35 seconds after it was begun,
  since the service may still write it. A mark the service refused for
  good is not waited for, and neither is one that a server of before
  carried, which a pass settles.
- **A write of a rule names the last change its writer's rights rest on**
  that is on its way, and the policy service answers at once where it was
  not told of it, so nothing is decided on what it held before and nobody
  waits (migration 000272, decision 7). `orgfence.Counted` reads the
  number as it counts the write: the highest in `org_marks` of the writer
  and the teams and projects they are in, so another's change holds
  nobody up. The answer is 409 `org.busy`. A role that comes with a seat,
  which garam links later as whoever confirmed it, stays due and is tried
  again. A purge names none, since the service decides nothing of it.
- **After each pass the platform tells the service up to which number
  everything was carried** (`RecordCarried`), of each organization whose
  number grew. `org_marks.since` is a thing's first mark that waits, so
  one that was changed twice, or a later change that went first, is not
  taken for the whole. `org_fences.told` keeps what the service was told.
  What could not be told is told by the next pass. Nothing is told while
  the feed is off, and `garam policy-feed start` numbers every thing a
  right rests on anew, so each is waited for until the service has it.
- **A database that was set back from a copy counts on from what the
  service was told.** `RecordCarried` answers the number of each
  organization it was told more of before. `org_fences.marks` goes on over
  it, and the marks that wait take the new number, as the service has
  their own already. `told` stays what was told, and grows once they are
  carried. Until the first pass after such a restore the service may take
  a write that rests on a change it was not told of.
- **How long it takes tells nobody what is being changed.** Who is not in
  the organization is refused before anything is waited for. A team or a
  project that the address names is waited for once a question was
  allowed, which is then asked again.
- What takes a right away, as suspending, removing, leaving, taking out
  of a team or a project, taking back a grant or an invitation,
  withdrawing a declaration, switching a bot off and ending a connection,
  waits for the marks on who asks alone and is held to them alone.
- `managing` in `internal/api/managing.go` lists the operations and
  which take away. One that reads its caller by `manager` and is not in
  it, or the reverse, answers 500, so its first test finds it. Deleting
  an organization is not among them, since it takes minutes. It asks for
  the right again before each step, and its first and its last write are
  each held to that (`heldTo`).
- Plugins and the credentials of their registries are not among them:
  they say what a bot's tools are, and give nobody a right in the
  organization.
- **A connection is asked about after its provider answered.** The
  provider takes a code once, so `CompleteConnection` exchanges it first,
  and asks and writes after that, again where it was overtaken. Where it
  is refused then, nobody keeps the tokens, and the provider is asked to
  revoke them, unless the organization has another connection with that
  provider, which a revocation may end with it. Ending a connection asks
  the provider to revoke it after the row is gone.
- **Nobody waits for a provider in the organization.** A renewal keeps
  the connection's row while it asks. A change of that connection waits
  half a second for the row, lets go of the organization, and tries again
  for as long as a renewal may take. Then it is held to the same question.
- **An operation whose first write is one of the policy service is held
  before it** (`orgfence.Fence.Hold`), as uninstalling an app, accepting
  its actions and letting it host bots are. Such a write counts as a
  change itself, and could not be told from somebody else's after. What
  is written to the platform's own rows after it, as the installation
  deleted or the registration token of an instance just made, is held to
  who asks. Not held are the further rules such an operation writes,
  which the policy service judges by itself, and the bot tokens revoked
  where hosting is taken back.
- What a machine writes of itself is held to nothing: an instance that
  registers or rotates its key, and an operator's exchange of one.
- **What a seat's acceptance gives rests on who confirmed it**, and on
  the teams, the projects and the pages it is of. They are asked for
  again where they changed before the bot was in its seat. So is what
  somebody confirms.
- **A page is compared by whom it is shared with**, itself and those
  above it (`cowork_reach`): one that a seat gives, and the one of a
  skill that is applied. No mark says it, so a request does not wait for
  the policy service to be told of it. Cowork reads and answers it, by
  the port `orgfence.Pages` that `serve api` is assembled with, in the
  write's transaction once that holds the lock: sharing, moving and
  deleting a page take the same one.
- What a member does about their own bot is held to nothing: offering
  it, applying, declining, and accepting terms or skills. No question is
  asked for it, and the store reads their membership or that the bot is
  theirs under the lock or on the row.
- **A page that is made for a skill is a page**, and is held to nothing.
  A bot is given it once it is applied.
- **Products are not held.** Who manages a product or a process may work
  on its items, and is given nothing by the policy service.
- The rules a person writes are not held yet.

**A team may stand under one other team of its organization**
([ADR-0394](./adr/0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)
decisions 15 to 17). `groups.parent_grn` names it, null at the top, and
at most five levels stand under one another. `createGroup` and
`updateGroup` take `parent`, and ask `iam:group.update` of the team a
team goes under beside what each asks already. A move, to the top too,
also asks `iam:group.member-add` on the team, since it says who reads
what others wrote to it
([ADR-0412](./adr/0412-who-may-add-a-teams-members-says-who-reads-its-mail-and-mail-with-no-contact-stays-with-who-received-it.md)).
Two moves cannot close a circle together, as each holds the
organization's lock. A move
writes the one row, and a deletion puts the teams directly beneath where
the deleted one stood. A role, a grant or a share given to a team
reaches its own members and nobody beneath it, and the policy service is
not told of the tree. A team's `parent` and `path` are answered up to the
first team the caller may not read: beneath that one, a team stands at
the top for them.

**Contacts**
([ADR-0394](./adr/0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)).
An organization's people, bots and teams are answered as one directory by
`listContacts`, `searchContacts` and `lookupContacts`: to a caller, its
teams' members and the teams above, beneath and beside them, and by
search the rest that its policies let it see. `internal/contact` reads
them from the rows there are, and keeps what it matches by for 30
seconds in the process. `contact_intros` holds what somebody wrote of
each, one line of at most 200 characters, none of them unseen:
`putContactIntro` writes a person's own, a declared bot's for who may
configure it and a member's bot's for who may register one with the
organization, and `updateGroup` a team's. It goes with what it is of. A
declared bot is introduced by its role until somebody writes one. How
a declared bot is drawn is kept beside its declaration in `bot_looks`,
set by `setDeclaredBotLook` for who may place it, and answered with the
bot among the contacts and the chats
([ADR-0438](./adr/0438-a-declared-bots-look-is-kept-beside-its-declaration-and-set-by-whoever-may-place-it.md)). No
bot's token writes any. An email address is never answered as a name. A
member's bot is answered as its seat, `grn:<org>/iam/seat/<id>`, read
from `bot_seats`, so the next bot of a seat is at the same address, and
`sendSeatMail` stores mail for the bot in it. A seat with no bot is
answered to who may read the organization's bots (`iam:bot.read`). They
may write to it, and it waits for the next bot. A seat stands in the teams of `bot_seat_teams`,
which putting its bot in a team or out of one changes too. A caller searches 60 times
a minute, counted by each process. An entry is matched by
those of its teams alone that the caller may read, and a team under one
the caller may not read stands at the top for them
([ADR-0409](./adr/0409-a-contact-is-matched-and-placed-by-the-teams-its-caller-may-read-and-a-bot-it-may-not-write-to-is-not-found.md)).
An entry says that another looks the same where one the caller may see
does. A request asks about 1,000 look-alikes at most, and an entry that
says nothing does not say that there is none.

**A team names who receives its mail**, `groups.contact_grn`, by
address. `updateGroup` takes only one who can receive then
(`group.contact_cannot_receive`), and asks `iam:group.member-add` first
where that is another than the one named, or nobody. `team_contact_receives` says who can: a
person in the team who is not suspended, a declared bot in it that is
switched on, and a member's bot that is switched on and in it together
with its owner. One who no longer can stays named, and `Group.contact`,
which who may change the team reads, says so with `receives`.

**A team's mail is `team_mail`**, kept by `internal/teammail`: a row is
one piece to a team, `in`, or one answer in its name, `out`. One
function says who receives a piece: the team's own contact, else the one
of the nearest team above, else the owners and administrators who are
not suspended. A piece that came while the team named nobody who could
keeps who received it, so a move of the team and another contact above
show it to nobody new (ADR-0412). Its writer never receives it, and a
bot the writer may not write to is passed over, which the policy service
is asked before the transaction that writes. The transaction decides
again under the organization's lock in its shared form, and begins again
where it meets a bot that was not asked about. `sendTeamMail` stores a
piece, 1,000 waiting at a team and 100 of one writer's, which it counts
under a lock on the team's mail taken after the organization's. A person
has `listMyTeamMail`, `takeTeamMail`, `replyTeamMail` and
`listMyTeamReplies`, whose answers they read, as those of
`listMyBotReplies`, while they are a member and not suspended. A bot has the routes of its own mail, where a
team's is listed for a client that asks with `teamMail`. The first who
takes a piece holds it while they receive, one piece has one answer, and
only who wrote the piece reads it. `receivedBy`, at a send, among the
contacts and on a team, names whose contact receives where the caller
may read every team up to that one, and is absent otherwise. A deleted
team leaves an answer of garam's to each piece nobody answered. An
account and a bot take what they wrote and what was answered them along,
and are named in no piece they held or received.
None of it wakes a bot. Not built: what a bot keeps, and who is gone.

**A directory's provisioning by SCIM 2.0 is not built.** ADR-0363
decisions 12 to 17 plan it as the next bundle: one `/scim/v2/` service
provider answering one organization per token, a SCIM User as a
membership or an invitation, `active: false` as a suspension and
`DELETE` as `removeOrgMember`, a SCIM Group as a team whose people the
directory alone changes, and bots outside SCIM.

**An organization is deleted as its owner was shown it**
([ADR-0422](./adr/0422-an-organization-is-deleted-as-its-owner-was-shown-it-once-its-clusters-deleted-its-bots-and-what-others-hold-stays.md)).

- `getOrgDeletionPreview` states the counts, the apps others installed,
  the clusters that still run bots and whether each can be told, and the
  orders that stay, with a `confirmation` that stands for them
  (`org.Confirmation`).
- `DeleteOrg` compares it under the organization's row lock
  (`Store.BeginDeletion`) and refuses with `org.changed`. Without one,
  only an organization of the caller alone is deleted.
- While it lasts, triggers of
  `platform/migrations/000216_org_deletion.up.sql` refuse a membership,
  an installation, an app connection and a declaration with
  `org.deleting`; a deletion that did not finish lapses after ten
  minutes. The trigger `orgs_begun` refuses to delete an organization
  whose deletion was not begun, or lapsed, or that the transaction does
  not name in `garam.org_deletion`, as `Store.DeleteOrg` does.
- `bot.Removal` has the clusters delete what garam declared on them and
  waits for their reports, answering `org.clusters_busy` past 20
  seconds. One the owner was shown as unreachable is not waited for.
- `DeleteOrg` asks for the right again after the clusters and before the
  last statement, and has every app connection revoked
  (`connection.Service.DisconnectAll`).
- An organization event says why an app of another organization is gone
  and how many bots that left on its clusters.
- Every service is asked to erase the organization before the last
  statement, and the request waits 20 seconds, answering
  `org.services_busy` past that, which the console words. Cowork erases
  2,000 pages of an organization a try, the deepest first, and is not
  done while more are left. From the first question
  (`Store.BeginErasing`, `org_deletions.erasing_at`) nothing takes the
  deletion back and it does not lapse: every other route of the
  organization answers `org.deleting`, its bots' tokens are refused and
  no new one is issued to them (`identity`, `refuseErasing`), and every
  `serve api` goes on with it once a minute (`Server.FinishErasing`,
  five minutes at most for one organization). What names no
  organization in its path stays open until the end: the `/v1/me` reads
  and the public links, until Cowork has erased them. A service that has
  not said done half an hour after the erasing began is not asked again
  and has its declaration run by the base in the deleting transaction.
  One a process finishes while another waits for it is a success to
  both. The gauge `garam_org_deletions_stuck` counts those an hour or
  more into being erased
  ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
  decision 15; [users.md](./users.md) §Erasing it).

**Deleting an organization reaches past this domain, and the schema is
what performs it.** `DeleteOrg` ends with one statement against `orgs`;
every row that goes does so through a foreign key declared `ON DELETE
CASCADE` or, where none names the organization (messages, errands and
their events), through migration 000216's trigger `orgs_leave_nothing`, so what
is taken is fixed by the migrations rather than by any code path. The
policy service deletes the organization's policies with its tombstone
(`policy/migrations/000010`). Directly: this domain's groups, projects, memberships and
invitations, the bots
`platform/internal/bot` owns, and the operators
`platform/internal/operator` registers. Through those:
a group's and a project's members, a policy's versions and attachments,
a bot's assignment, and an operator's keys and the tokens exchanged
under them. Before the cascade, `platform/migrations/000047`'s trigger
on `orgs` holds the bots' execution rows and then the operators'
registrations, in the orders [bot-records.md](./bot-records.md) and
[machine-identity.md](./machine-identity.md) state.

One of those reaches further than one organization. A consent
relation is a pair, so deleting one organization removes the relation
the other is still a side of, without that organization acting
(ADR-0035). The certificate authority an earlier release gave an
organization is no longer among what goes: ADR-0121 dropped its table.
What does **not** go is the user accounts of the members, which the organization
does not own, and the orders others placed with it.

`getOrgDeletionPreview` is counted on the server rather than assembled
from a list the caller happens to hold;
[api-surface.md](./api-surface.md) §What decides the rest holds what
authorizes it.

This domain owns its action constants (`ActionOrgRead`,
`ActionGroupRead`, `ActionProjectRead`, `ActionPolicyCreate`, …) —
including the policy management actions, which the api server enforces
before it relays the write to the policy service, the consent
management actions (ADR-0035), which it enforces over the relation
`platform/internal/message` stores, and reading an organization's
bots, which it enforces without `platform/internal/bot` importing
this package back — and `Role.Actions` maps each role to the action
patterns it grants; `ActionsFor` does the same for the role names a
`Group` or `Project` carries as data. No role holds a wildcard over
bots, and none holds one over operators: ADR-0012 keeps provisioning
outside garam, so each bot action a role grants is granted by name and
a later one is a decision rather than an increment, and an operator's
three are named the same way — a wildcard would have granted deleting an
operator before anybody decided it (ADR-0045, ADR-0070).
`iam:bot.watch` is granted by no role at all, which is that reason
carried further — ADR-0022 separates watching from reading so an
organization may withhold it, and a role naming it would settle that for
every organization instead. The authz evaluator decides (decided, not
built: [ADR-0146](./adr/0146-the-platform-decides-through-the-policy-service-which-stores-an-organizations-policies-and-holds-its-role-links.md) has the policy service decide, and a role
becomes a role link the platform writes from the membership). Groups and
projects are addressed under their organization's HTTP paths, and their
GRNs carry the owning org in the organization segment, so a group or
project role is scoped to that resource alone ([authz.md](./authz.md)
§Role-derived statements).

**Every table says whether a company's download has it**
([ADR-0479](./adr/0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)
decision 3). The list is `tableOwners` in
`platform/tests/integration/table_owners_list_test.go`: each table is in,
with its part of the file (`documents`, `tasks`, `organization` or
`records`) and what tells its rows apart where it holds both, or out, with
the reason. A column of an `in` table that is out is named too, and every
`bytea` column and every column named as a secret has to be. The policy
service's list of the same kind is in
`policy/crates/grant/tests/company_data.rs`. A test of each fails for a
table that has no line.

**An owner downloads what the company made as one sealed file**
(ADR-0479). `platform/internal/orgexport` keeps a row of `org_exports`
for each and makes it in `serve api`, one at a time in a process, where
the deployment has a store of objects. The routes answer
`org_export_unconfigured` without one, and while `GARAM_ORG_EXPORTS` is
not set, as it is until what the page says is true: that email is in the
file, and that every owner and administrator is told
([deployment-needs.md](./deployment-needs.md)). Each version of a rule in
the file says under `dividedActions` whether it was stored since the
actions were divided, which is how its text is read
([authz.md](./authz.md)).
The console then shows nothing of it. Its page is "Company data" in an
organization's settings, for an owner alone ([web-app.md](./web-app.md)).

- **Preparing and downloading are an owner's in person.** `ownersSession`
  (`platform/internal/api/org_export.go`) takes a browser's session alone,
  in its cookie: a bearer is refused whatever it names, and so is a
  program's session put in the cookie. The person signed in within 10
  minutes, or is asked to with `sign_in_again`. Only who prepared a file
  downloads it. Any owner lists, cancels and deletes, in any session.
- **The owner's role is asked for with the permits left out**, so no rule
  gives it to anybody.
- **Every owner and administrator who is not suspended is told**, who did
  it among them, by an Inbox row of the kind `company` in the transaction
  that asks for a file and in the one that records a download. That one
  is committed before the first byte, and where it cannot be written
  nothing is sent. Who asked is told where the file failed.
  `listMyInbox` lists these rows among those of tasks and events, each
  with who asked for the file, to a reader who is an owner or
  administrator at that moment and not suspended. Nobody else is shown,
  counted or marks one.
- **A download is cut within one piece of 4 MiB**, short of its length,
  where the file has ended or its reader is no owner any more, is
  suspended or has signed out. The 10 minutes are asked at its beginning
  alone. `Range` is not taken.
- **3 are begun in 24 hours** by an organization, and one at a time.
  What all of a deployment hold together is `GARAM_ORG_EXPORTS_LIMIT` at
  most, one that is being prepared counted as what its organization
  keeps, and `garam_org_exports_held_bytes` is what they hold.
- **What could not be put in is listed** with what opens each, and with
  the title of a page or task where the owner may read it.

How the file is made:

- **Each package that owns `in` tables writes its own part**
  (`orgexport.Part`), and `CompanyParts` in
  `platform/internal/cli/org_exports.go` lists them. The connections' part
  is in `orgexport`'s own store. A test fills an organization with a value
  in every column of every `in` table and looks for each in the file, and
  for none of what is out or of another organization.
- **The policy service's part is asked for by two operations of its
  own**, `ExportPolicies` and `ExportAuditRecords`, which the platform
  alone may call ([audit.md](./audit.md)). `policyrelay.Export` writes
  `organization/rules.json`, each rule with all of its versions whoever
  wrote it, and `records/rules-and-refusals.jsonl`. A record there has the
  shape of `listAccessLog`'s line with three fields beside it: `service`,
  which asked or wrote, `rules`, by which something was refused, and
  `partOfChange`, the line of `records/changes.jsonl` a write was part
  of, as the log shows that change alone. A guardrail of another
  organization, which decides on what its member asks here, is
  `another-organization`, and a message that was refused does not say
  whom it was to. The refusals of a day that were counted and not kept are
  one line, `refusals-not-kept`.
- **Email is in it** (ADR-0476): the domains, addresses, settings,
  readers and who is stopped among the organization's, the threads and a
  line for each email received and sent under `email/`, and beside them
  one `.eml` file for each that is not spam and not held. Each counts
  towards the file's bound.
- The file is a ZIP that a person opens and a program reads. A page is
  Markdown, with `.page.json` beside it for its values and
  `.comments.json` for its comments, and a folder of its name holds what
  is under it. Its form has a version, and tests compare a made file, and
  the names of the files and fields that the parts write, with what is
  kept. Its `README.txt` says what is not in it.
- It holds at most 100,000 files whose names have 32 MiB together, as
  the names are in memory until the last is written. One past that fails
  and is not tried again.
- **A page's file is in whole or left out.** Every piece of it is opened
  before the first is written, so one larger than 64 MiB is read from the
  store twice.
- What does not open under a key that did is left out, counted, and named
  by kind and ID in `org_export_passed` and in `manifest.json`. A key, a
  store, a database or the policy service out of reach is waited for, and
  after three tries the file has failed.
- An organization has one file, for 3 days. It goes at once where another
  is ready, where it is deleted, and where who asked is no active owner
  any more. Its key goes in that transaction.
- What one may hold is what an organization's files and pages may hold
  together, and it counts towards neither.

**An owner allows garam's staff to read** (ADR-0479 decisions 10 to 12).
`platform/internal/staffaccess` keeps a row of `staff_grants` for each
time: who allowed it, why, when it began and when it ends. The routes
under `/orgs/{org}/staff-grants` answer 404, to an owner too, where the
deployment names no staff
([deployment-needs.md](./deployment-needs.md) §Garam staff access).

- **It is an owner's in person**, as a download is: `ownersSession`, in
  the browser's cookie, signed in within 10 minutes. Any owner lists the
  grants and ends one, in any session and with no new sign-in.
  In the console it is "Garam staff access" in an owner's General, which
  shows nothing of it where the routes answer 404.
- **It names what it opens.** `staff_grant_scopes` has of a team or a
  project its documents, its bots or both, and a task by its ID. A team
  opens no task. What the organization does not have is refused 404.
  One who allows a task they may not read is answered its ID and no
  title.
- **It ends by itself**, 1, 3 or 7 days after it began. The database says
  when it begins, by its own clock. It refuses a row with no end or a
  later one, and any change of a row but its end. What it opens is
  written in the transaction that makes it, and a later one adds nothing.
  A change ends the grant and makes another.
- **It ends at once where who allowed it is no owner who may act any
  more**: given another role, suspended, or gone. A trigger on
  `org_members` ends it, whichever way that came about, and writes garam's
  own line `staff_access_ended` in `org_changes`.
- The reason is sealed under the organization's space key. One that does
  not open is left out, and the grant is listed and ended all the same.
- Each act is a line of `org_changes`, and an Inbox row of the kind
  `company` for every owner and administrator who is not suspended, who
  did it among them.
- **What staff are answered is a line of `staff_reads`**
  ([audit.md](./audit.md)).
- A company's file has both, as `records/staff-grants.jsonl` and
  `records/staff-reads.jsonl`. The rows go with their organization.
- **Restoring a backup ends every grant**, as it ends every sign-in: one
  that was ended since the backup would stand again.

**Garam's staff read what a grant opens by routes of their own**, all
`GET` under `/v1/staff/orgs/{org}/`. They are garam-server's and not in
the contract. One table names them (`staffRoutes` in
`platform/internal/api/staff_read.go`) and one function, `staffMay`,
decides each:

- **Who**: an account `GARAM_STAFF_READERS` names, in a browser of its
  own, signed in within 12 hours, with a name set. A bearer token is no
  such session, and neither is a request another site made.
- **What**: what a grant opens at that moment, by the database's clock.
  No policy is asked, no role counts and nothing is remembered. Every
  refusal is the answer of a path that does not exist.
- **Being staff opens no other route.** Each of them answers a member of
  staff what it answers a stranger.

| Path after the organization | What it answers | What opens it |
|---|---|---|
| `access` | what is open there, until when | any grant |
| `groups/{thing}/documents`, `projects/{thing}/documents` | the pages and files shared with it by name or through a page above, by ID and title | its documents |
| `documents/{document}`, its `comments` and its `file` | a page's text, values and sheet, its comments, its file | the documents of a team or project it is shared with |
| `tasks/{task}` | the task as the company's file has it | that task |
| `groups/{thing}/bots`, `projects/{thing}/bots` | the bots that stand in it | its bots |
| `bots/{bot}`, its `runs` and its `records` | what it is set to, when it ran and for whom, what it changed and called | the bots of a team or project it stands in |

- A person's own bot stands in a team only where its owner does too. A
  team or a project made again under the same name is another one than
  the grant named.
- The runs are those that who may configure the bot is listed: of one
  that a person's own words began, only that it runs.
- No answer has a word of a chat or an email, or names a task by its
  title. What a page or a task links is named by its ID and asked for by
  itself.
- A list answers 100 things and a `next`, which `after` takes.
- A file is answered in pieces, and the request is decided again before
  each. One whose grant ends is cut within a piece, or goes on under a
  line of its own where another grant opens the file.
- They read over four connections of their own, whose every transaction
  the database holds to reading. The line is written beside them.

## Kept secrets

An operation that answers a secret answers a bot none: what it would
have answered waits in `kept_secrets` for a person to take
([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
decision 8). Nothing keeps one yet: no bot reaches those operations.

- The answer is sealed under the organization's space key, bound to the
  operation, the person it waits for, `of` and the expiry, so a row
  changed in any of them opens nothing. `of` is held as written, since
  not every thing has a type a GRN is declared for, and it never names a
  person.
- An answer is kept, and taken, only where it holds what its operation
  answers; one of another shape is refused and not deleted.
- `listKeptSecrets` answers what waits for the caller, without the
  secrets. `takeKeptSecret` answers one once, with `no-store`, and
  deletes it. Another person's, an expired one and a taken one are 404.
  So is one that opens nothing any more, and the list leaves it out: a
  revoked, accepted or expired invitation, a withdrawn or retired key, a
  spent, replaced or expired registration token.
- A suspended member is refused both routes.
- A take asks what the operation's own route asks, now: inviting, and
  whatever an invitation to that role asks beside it;
  `iam:instance.register` or `.reissue` on the installation; for an
  operator's key `iam:operator.reissue`, or `iam:operator.register`
  while the operator has had one key only. A refused take leaves the
  secret waiting.
- It is gone after 24 hours, or when what it opens ends if that is
  sooner, with its organization and with the account it waits for.

## Products

An organization keeps the products it makes in `platform/internal/product`
([ADR-0266](./adr/0266-an-organization-keeps-products-with-processes-and-a-board-of-items-and-shows-a-promotion-in-the-store.md)),
with the words the desktop uses for its own: a product has a manager,
processes (each with an owner and the processes that may follow it), items
that are open, waiting or done, and a promotion the Store shows.

- A product is published only with a promotion and at least one process.
- A cover is a PNG, JPEG, WebP or GIF of at most 512 KiB, kept as bytes and
  served from its own path; SVG is refused.
- A product has a kind (`code`, `docs`, `design`, `ops` or `other`) and a
  duration in hours (0 for none stated), both part of its promotion
  ([ADR-0275](./adr/0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)).
- `iam:product.read` and `iam:product.work` go to every member and
  `iam:product.manage` to owners and administrators; no machine identity
  holds one. An item is worked by its process's owner (or a member of the
  group that owns it) and the product's manager; an administrator holding
  `iam:product.manage` may act for either.
- garam's `api/openapi.yaml` (tag `product`) is authoritative for the
  routes, and `platform/migrations/000114_org_products.up.sql` for the
  tables.

### Chat

Members and bots of an organization talk in its chat
([ADR-0274](./adr/0274-an-organization-has-a-chat-between-its-members-and-bots-that-the-console-shows-first-in-its-menu.md)).

- A message goes to a participant (a member, a bot record, an active
  registered bot or a bot placed on one of its clusters, a live
  declaration of kind `Bot` on an instance of the organization) or to
  one of its groups, and is kept with the organization. A recipient of
  another organization and one that does not exist are refused alike.
- A direct message is read by its two participants alone, administrators
  included; a group's message by the group's members.
- `iam:chat.read` reads and `iam:chat.post` writes; owners,
  administrators and members hold both.
- A bot placed on a cluster is written to only where `iam:bot.chat` on
  that bot allows the caller, which owners, administrators and members
  hold until a forbid narrows it; `listChatBots`
  (`/v1/orgs/{org}/chat/bots`, under `iam:chat.read`) lists the ones the
  caller may chat with, each with its instance, the instance's name
  ([ADR-0303](./adr/0303-a-person-chats-with-the-bots-an-organization-placed-on-a-cluster-that-iam-bot-chat-allows-through-the-organizations-chat.md)).
  A person's message to it is that bot's chat turn, which its process
  takes as the person's instruction and answers into the same
  conversation ([messaging.md](./messaging.md) §A cluster bot's chat
  turns, [ADR-0360](./adr/0360-a-message-a-person-posts-to-a-cluster-bot-is-a-chat-turn-its-process-polls-apart-from-its-mailbox-and-its-answer-returns-to-the-conversation.md)).
- A message may reply to one of its conversation (`repliedTo`), and a
  page of messages gives the reply what it quotes
  ([ADR-0419](./adr/0419-the-server-gives-a-reply-the-message-it-quotes-and-gives-a-cluster-bot-the-quote-with-its-turn.md)).
- A conversation with someone who has since left stays readable to the
  other, and is closed to writing.
- Unread is a per-reader mark that only moves forward and stops at the
  last message the reader was shown; a group's unread starts when the
  member joined it. Both lists are read in pages by a cursor.
- A page of the latest messages of a person's chat with a cluster bot
  may carry what the bot suggests they say next, which they stop per
  chat
  ([ADR-0423](./adr/0423-a-bots-suggestion-of-what-to-say-next-is-held-in-memory-alone-and-given-to-the-person-of-the-chat.md)).
- Each person names and archives a chat for themselves
  (`setChatSettings`), and a message written in an archived chat takes
  it out of the archive. `deleteChat` removes a person's chat with a
  bot and its words, and asks the bot to forget the
  engine's records
  ([ADR-0413](./adr/0413-a-deleted-chat-goes-in-one-transaction-and-the-name-of-its-conversation-is-kept-until-the-bot-says-it-forgot.md),
  `platform/migrations/000209_chat_settings.up.sql`). Another's chat
  answers as one that is not there. A bot that is gone is listed by the
  name it had, marked gone.
- A registered bot reads and answers the chat with its own credential
  ([ADR-0276](./adr/0276-a-registered-bot-chats-through-its-own-credential-and-the-console-shows-the-chats-in-a-dock-and-in-its-list-column.md)):
  `listBotChats`, `listBotChatMessages`, `postBotChatMessage` and
  `readBotChat` under `/v1/orgs/{org}/registered-bots/{bot}/chat`, the same
  handlers over who is acting. The credential names the bot, so it is
  the sender; no session opens these routes, and no `iam:chat.*` action
  is asked of a bot. Ending the registration revokes the credential and
  closes the chat.

### Cowork

An organization keeps its Cowork as a tree of typed nodes in drawers
([ADR-0287](./adr/0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)).
Its documents and folders of
[ADR-0277](./adr/0277-an-organization-keeps-documents-in-folders-that-members-edit-together-and-the-console-lists-them-second-in-its-menu.md)
became its pages, canvases and drawers in migration `000130`, each with
its ID, authors, times and versions, and their tables and operations
went ([ADR-0300](./adr/0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md)).

Accepted and not built: [ADR-0356](./adr/0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
replaces the list below once its migrations land. Until then, the list
below is the Cowork, except that access is decided per page by the
policy service ([ADR-0373](./adr/0373-a-page-is-an-iam-document-the-platform-feeds-and-its-shares-listed-only-home-and-default-role-are-policies-the-platform-writes-and-every-page-route-asks-on-the-page.md), [authz.md](./authz.md)) and an
organization's `coworkDefaultRole` is the role its members hold on a
page nothing narrows, and that what a page says is sealed
([ADR-0379](./adr/0379-the-cowork-is-sealed-in-its-storage-layer-under-space-keys-openbao-wraps-an-outage-refuses-rather-than-stores-plaintext-and-a-worker-in-every-api-process-seals-the-rows-before-it.md),
`platform/internal/seal`). What it decides:

- Every node is a page under a parent, any depth, named by its ID; a
  parent defines its children's properties beside the built-in ones,
  and shows them as a table, a board, a calendar or a list.
- A folder is a page at any depth marked on its sealed sheet
  ([ADR-0401](./adr/0401-a-cowork-drawer-is-a-page-at-the-top-whose-sealed-sheet-is-marked-and-the-mark-changes-nothing-of-who-may-do-what.md)):
  its views may sort by last change, size or type, the list of pages
  and the tree answer `folders: true` and may leave out files under
  pages, and who may do what is as for any page.
  A sheet's views make no page a folder, a drawer the node operations
  make stays a folder with no field, and a to-do or a schedule is not
  marked (garam ADR-0410).
- The mark was named `drawer`, which is still taken and answered beside
  `folder` (garam ADR-0439). A request that says both and differs is
  refused with `cowork.folder`; one that says `drawer` alone is refused
  as `cowork.drawer`. The sealed sheet holds both, so a server put back
  to the version before reads and writes it.
- A template is a top page whose sealed sheet says `asTemplate`
  (garam ADR-0436). `templateOf` saves one from a page its caller
  reads, taking the title, body and property definitions, and starts it
  as its maker's to share; `fromTemplate` starts an ordinary page from
  one, copying no file and telling nobody the body names. The store
  leaves a template out of every list of pages, holds no page under it,
  plans no wake and announces no change of the page; the streams of
  those who have it open still carry its text. It is read by ID, listed
  by the templates operation to whoever may read it and found in the
  trash. A person alone saves one.
- Everything a page stores is sealed under a key derived from its
  organization's space key, which the Transit key `cowork-root`
  wraps; the PC's personal Cowork seals under a key in the OS
  keychain. No index holds a title, body, property value or link in
  plaintext: views, search, backlinks, 받은 일 and 내 일정 open the
  pages the caller may read and decide in memory. A pending wake's
  page and minute are the only time kept in plaintext.
- A browser is to keep a member's unsaved writing sealed under a draft
  key of that member's own
  ([ADR-0440](./adr/0440-the-browser-keeps-only-a-persons-unsaved-writing-on-a-cowork-page-sealed-under-a-key-the-server-gives-that-person-alone.md)).
  The server holds the key under the space key, answers it to that
  member's browser session alone and deletes it with the membership;
  no browser keeps writing yet.
- A page is an `Iam::Document`. Shares name view, comment, edit or
  manage for a person, a bot or a team; "only those listed" is a
  forbid on the page and those under it; no page is left without a
  manager; a bot's home is its owner's and its own, its memory always.
  An organization sets the role its members hold by default.
- Every edit lands at once. Versions record who changed what and why,
  and a page or a subtree goes back to a version, or one principal's
  changes since it are taken back, as new changes. This is built
  ([ADR-0380](./adr/0380-every-change-to-a-page-is-a-row-of-its-own-versions-gather-them-a-revert-and-a-take-back-are-new-changes-and-a-bot-edits-blocks-by-their-line-breaks-id.md)),
  and the list below has it.
- Rows written before it start at key version 0; every `serve api`
  process seals them and reports what is left, and a later migration
  refuses version 0. That migration is not built, so a row at version 0
  is still read.
- While OpenBao cannot be reached, a space whose key a process has
  opened goes on; anything else answers 503 and writes nothing.

- A node is a `drawer`, `page`, `chat_room`, `schedule`, `todo`, `file`
  or `canvas` at a path unique in the organization; a rename is a move.
- Only a drawer holds nodes, three deep. A drawer names its nodes'
  fields, default type, template and view, and a node's properties are
  refused unless its drawer's fields take them.
- `.trash` and `.memory` are reserved. Deleting moves into the trash;
  restoring returns to the drawer left, or the top. Deleting for good is
  the author's or theirs with `iam:document.manage`. Members do not reach
  the memory, but for a bot's owner, whom `bot_memory_owners` names,
  reading its drawer. No policy is asked of that, so no permit opens it
  ([ADR-0393](./adr/0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
  decision 10). They list and delete it across organizations, a member
  still or not (`listMyBotMemories`, `deleteMyBotMemory`), and the bot's
  PC deletes the pages it has written down (`forgetMovedMemory`), each
  at the version it wrote.
- Every change is merged over the version it was written on, and is a
  row of its own in `cowork_changes`: who, when, the item, revert or
  take-back it was for, a note, and what stood before
  ([ADR-0380](./adr/0380-every-change-to-a-page-is-a-row-of-its-own-versions-gather-them-a-revert-and-a-take-back-are-new-changes-and-a-bot-edits-blocks-by-their-line-breaks-id.md),
  `platform/migrations/000185_cowork_versions.up.sql`).
  - Body, property and sheet changes gather in one automatic version
    for five minutes or 50 changed blocks; a version can be named, and
    a name closes it. Any other change is a version of its own.
  - A page, or a page and those under it, goes back to a version or a
    moment, refused whole where it would change a page the caller may
    not write. One principal's changes since a version are taken back,
    leaving what others changed after. Both are new changes. A page of
    a bot's memory goes back the same way, for the bot and for its
    owner.
  - Updates and their checkpoints are deleted after 30 days, every hour
    by each API process, so one principal's changes are taken back that
    far. Versions and the rows of `cowork_changes` stay.
  - `cowork_page_bytes` counts what each page holds, kept by triggers in
    the transaction that writes, and an organization's use is their sum.
  - A block is a line of the body, named by the Yjs item ID of the line
    break that opens it, `first` for the first line. A bot edits by
    block; another bot's edit of the block within three minutes is told
    when to retry, and a person's is never refused. A bot writes at
    most 60 times a minute in an organization.
  - Someone else's change that newly mentions or assigns a person, sets
    an item they answer for to `review`, or finishes a task they asked
    for is one notice for each page (`listMyCoworkNotices`), unread
    until they mark it. It keeps no title; the title is opened for a
    person who may still read the page.
- A page with an assignee is a task
  ([ADR-0381](./adr/0381-a-task-is-its-page-its-moves-questions-and-answers-are-sealed-beside-it-an-index-names-who-is-in-it-and-giving-one-shares-that-page-alone.md),
  `platform/internal/document/task.go`,
  `platform/migrations/000187_cowork_tasks.up.sql`). The rules are
  garam's `lib/cowork`.
  - It changes by moves, and a status or an assignee set as a value or
    by a revert is recorded as one. What it waits on (`next`), who asked
    for it (`requested_by`) and what it is from (`origin`) are written
    by the server alone.
  - A question is sent with a move and is not changed. The first answer
    stands. A change of the assignee takes back every open one.
  - Moves, questions and answers are sealed under the page's key. The
    index holds the principals of a task, when it last moved and when it
    was done, and says neither which of them is the assignee nor any
    other status.
  - Giving a task shares its page alone with an assignee who may not
    write it, and needs `document.manage` for that, in a revert and a
    take-back too ([authz.md](./authz.md)). A task under no page is shared with its
    maker and its assignee alone. For a bot its organization runs, the
    person whose chat turns it holds stands in for the maker's owner
    and is its `requested_by`, where that is one person who may make a
    page ([ADR-0434](./adr/0434-a-bot-its-organization-runs-makes-a-task-under-no-page-for-whoever-asked-it-in-the-chat.md)).
  - The tasks that name a person in all their organizations are one
    list, and their notices another. Both leave out a page they may not
    read, and count without it. No change of a page wakes a bot, which
    reads its own lists, and a task is no meeting whatever its `when`
    holds.
- **A task is a row of the base and no page**
  ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md),
  garam ADR-0475). It is sealed under the organization's space key, read
  by who is in it, and links pages. A page's assignee and status then
  give nobody work, giving a task shares no page, and a page tells a
  person by an event the Inbox takes. The errand below goes with the
  task, and Cowork keeps what its bot read. Each change of a task leaves
  who made it, when and to which parts, without its words
  ([ADR-0470](./adr/0470-a-task-keeps-a-row-for-each-change-that-says-who-made-it-when-and-to-which-parts-and-no-word-of-it.md)).
- **No task of before is moved**
  ([ADR-0499](./adr/0499-no-task-of-before-is-moved-and-every-organization-is-marked-moved.md)). A page that was
  one stays a page. Every organization is marked moved, by a migration
  or as it is made. The old operations answer 410, and they and their
  tables, whose rows are frozen, are still to be removed.
- **Cowork tells the Inbox by events** (ADR-0467 decision 13).
  A mention, a reply or a share is an event
  of one reader and a link, and a comment deleted or a share taken back
  sends one that takes the row back. A comment asks who may read before
  it writes. A mention in a page's body and a share are asked about as
  the Inbox takes them, and a share tells those it names and no team
  ([ADR-0495](./adr/0495-a-mention-in-a-pages-body-is-asked-about-as-the-inbox-takes-it-and-a-share-tells-those-named-alone.md)).
  A row of the Inbox is deleted a year after it came, but for a move's
  while its task has a question still open.
- **An organization turns Cowork off and on** (ADR-0467 decision 14,
  garam ADR-0475 decision 16). `org_services` keeps who changed it and
  when, and one nobody changed is on. `iam:org.edit` changes it by
  `PUT /v1/orgs/{org}/services`, which the organization's changes record
  and which is refused until its tasks are moved. While it is off every
  operation of the organization's Cowork answers 403 `service.off`, a
  bot's too, a public link 404, the lists under `/v1/me` leave the
  organization out, the live connections of its pages end, and a meeting
  that comes due calls nobody. A bot's memory with the past of its
  pages, the skills the organization applied, its sealing key, the
  routes under `/v1/me/errands`, tasks and the Inbox go on, and nothing
  is deleted. A page's title stays on the access log's lines and among a
  seat's rights, each shown only to who may read the page.
- **A task has up to five helpers beside its assignee** (garam ADR-0521,
  [ADR-0504](./adr/0504-a-tasks-helpers-are-in-its-sealed-head-and-each-helper-bot-has-runs-of-its-own.md)).
  `createTask` and `setTaskHelpers` name them, and who may give the task
  on writes them; a helper takes themself off. They are in the sealed
  head and are parties of the task: they read, comment, write progress
  and ask the assignee, and make no other move. Each join and leave is a
  move, and who joins is told. A helper bot is started by joining, by a
  comment, by a question to it and by the answer to its own, in a run of
  its own with its own rights. A write that ends the task, gives it on,
  deletes it or takes a bot off stops that bot's runs, and giving it on
  starts no helper again. The organization's data file names them.
- **A task made in a page shows its line to the page's readers** (garam
  ADR-0521,
  [ADR-0508](./adr/0508-a-tasks-page-is-written-once-and-its-line-is-asked-of-the-page-at-every-read.md)).
  `createTask` takes `madeIn` from who may write the page, once.
  `GET /v1/orgs/{org}/page-tasks` answers title, assignee, helpers,
  status and due date to whoever reads the page at that call, and a task
  says `madeIn` to them alone. A link or an origin adds nothing to the
  list.
- **Links are previewed as they are now** (garam ADR-0475 decision 14).
  `POST /v1/orgs/{org}/links/preview` answers a page of the
  organization to who may read it and a task to who is in it, and
  `POST /v1/me/links/preview` a copy of a personal page to its owner and
  who it is shared with. What may not be read and what is not there both
  answer `hidden`. A page answers `off` while Cowork is. A link of
  another kind, an `https` one, and a page whose service does not answer
  in two seconds or whose title does not open answer `unavailable`.
  A run a person began is marked by a marked page or task before it is
  answered; one nobody wrote the turn of gets `hidden` for it, counted
  by link in `Garam-Outside-Left-Out`, as a preview stands for the link
  asked and none is left out of the answer.
- **A task names only what its writer may read** (garam ADR-0475
  decision 14). `createTask` and `linkTask` take a link to a page of the
  organization its writer may read, with the scope to read pages where
  the token names scopes, or to a task they are in. One they may not
  read and one that is not there answer the same 404, a service that
  does not answer is 503, and a page while Cowork is off 403
  `service.off`. A copy of a personal page is no link of an
  organization's task. A locator is a kind of place and its ID and is
  not looked up. Taking a link off checks nothing, and a link the task
  has, said again by who writes it, is answered as it is. An origin
  names a message or a mail of the writer's own, which is checked and
  never read into the task, or a page or a part of one they may read.
  Making, linking and giving a task answer `unshared`: the linked pages
  its assignee may not read, each with whether the writer may share it,
  of those the writer reads.
- A page's and a canvas's content is also Yjs state, kept beside the
  node and folded after 500 updates or ten minutes without one, the
  updates kept; the body stays its text. People
  editing on screen exchange Yjs updates, so two changing one paragraph
  both keep their work, and an editor that comes back is sent what it
  missed by its state vector. A whole text written over a version, as a
  bot, the CLI or an import writes, is merged as before and made one
  update, and one over a version an editor's pushes took over is merged
  too. The platform runs
  the Yjs reference in goja, from the bundle `platform/yjs` builds
  ([ADR-0338](./adr/0338-an-organizations-pages-and-canvases-keep-their-content-as-yjs-state-run-in-goja-and-a-whole-text-write-is-merged-into-one-update.md),
  `platform/migrations/000151_cowork_live.up.sql`).
- The editors reach that state by four routes under a node's `live`,
  each needing `iam:document.write`: join answers the whole state and
  its revision, push merges one update, catch-up answers what a state
  vector lacks, and a server-sent stream carries every later update with
  its revision, the blocks a bot is writing and the pages that changed,
  neither with any text. Each update is announced over Postgres
  LISTEN/NOTIFY from the transaction that kept it, naming only the node
  and the revision, so a stream in any process reads the update from the
  table and a bot's whole-text write reaches it as one update. The
  stream replays nothing and drops for a reader that falls behind; the
  editor reads the revisions and catches up. Only a page or a canvas is
  edited live (`cowork.not_live`), and an update that does not apply is
  refused (`cowork.live_update`).
- A person who may edit a page or a canvas sends their place on it,
  and the stream gives it, with the name and colour the server reads of
  them, to people who may read the node. It is announced between the
  processes sealed, on the update's channel, kept nowhere, bounded per
  connection and per person, and dropped by a screen 30 seconds after
  the last of it
  ([ADR-0428](./adr/0428-a-persons-place-on-a-page-goes-to-its-readers-over-the-live-stream-and-is-kept-nowhere.md)).
- Search matches names and bodies under a path, leaving out the trash
  unless the path is in it.
- A file node keeps one file, 500 MiB at most, and an organization's
  files take 10 GiB, both settings. Each is sealed in pieces of 4 MiB
  under a key of its own and kept in an S3-compatible store
  (`platform/internal/document/postgres/upload.go`; ADR-0385, and
  garam's ADR 0387). What pages say, and the files kept in the database
  before there was a store, take at most 1 GiB beside that. Without a
  store no file is taken, and those in the database are read as before.
  The store's port is `platform/internal/blob`, below Cowork, so the
  base may use it too. Beside reading an object whole it streams one
  under a limit the caller gives, and fails past the limit rather than
  answer a part
  ([ADR-0476](./adr/0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
  decision 7). The sealing of a piece is garam's `lib/cowork`.
- A file is sent as an upload of numbered parts. Its room is held from
  the start, and a part is kept as it arrives, so one that broke off
  goes on from `getCoworkUpload`. It lapses 24 hours after its last
  part. The page, or its version, is made when the upload finishes. A
  person or a bot has 20 open at once in an organization, and a bot's
  whole upload is one of its writes. Who sends is asked about at every
  part. Their unfinished uploads reserve a quarter of the organization's
  room at most, or one file alone past it. Whoever started an upload
  cancels it without the page, and so does an owner or an admin.
- A process holds 16 pieces at once for what is sent and 16 for what is
  taken: 4 of each for a person or a bot, a bot's counting against its
  owner too, and half for an organization, past which it answers 429. A
  piece has a minute to cross, and the next is read once it has left. A
  download ends a minute after it starts plus a second for every
  256 KiB it answers, and a range takes up one cut off.
- A file goes with the last page and version that name it. Its room is
  back once the store has deleted its objects: seven days later, a
  setting, or at once for an upload given up. The rows in
  `cowork_object_deletions` are those still to delete
  (`000194_cowork_uploads.up.sql`).
- A file is read whole or by one range, with `If-Range` against its
  `ETag`, by a member or a registered bot; several ranges get the whole.
  Only the pieces a range touches are read and opened, one at a time,
  and a process keeps the last 16 opened, for a minute. Who asks is
  decided on every request. An answer that cannot be completed ends
  short of its `Content-Length`, with the connection dropped.
- `?version=` reads the file that version had, and a revert takes the
  file back. A version that recorded no file leaves the page's file as
  it is.
- `garam cowork files sweep` lists the objects under the deployment's
  prefix that no row names and are older than 7 days, photos' among
  them, and deletes them only with `--delete`.
- Not built: the move of the files in the database (ADR-0385).
- Members with `iam:document.write` pin up to 20 nodes for the whole
  organization; a pin is no version, and the memory or a node in the
  trash is not pinned
  ([ADR-0288](./adr/0288-an-organization-pins-cowork-nodes-reads-its-whole-tree-at-once-and-the-web-console-draws-its-cowork.md)).
  Pins are deprecated for each person's own favorites
  ([users.md](./users.md) §Memberships, names and settings), and stay for
  released clients.
- `previewCoworkPageMove` makes a move in a transaction it rolls back and
  answers whether who may reach the page would change, with a stamp of
  the change: the restricted pages above the page and the shares that
  reach it. A change that comes from a policy the organization wrote
  itself is not said. A move that names a stamp as `confirmed` is made only while
  the change still has it (409 `cowork.move_changed`). A move puts no
  folder under a file page or the skills' page
  ([ADR-0429](./adr/0429-the-order-folding-hiding-and-favorites-of-a-persons-cowork-menu-are-their-preferences-and-a-move-says-what-it-would-change-before-it-is-made.md)).
- The tree is one read of up to 2000 nodes without bodies, the trash and
  the memory drawers included and what they hold left out; the web
  console draws it, with the pins, in the list column of its Cowork
  entry, and opens on the root drawer.
- A chat room holds up to 50 members and active registered bots, who
  talk in it in messages of up to 32 KiB; posting joins the room, and a
  bot reads and posts with its own credential only in a room it is in.
  A meeting started in a room is a page in the room's drawer whose body
  is the notes, one on at a time, with who takes the notes; an action
  item is a to-do linked from them
  ([ADR-0293](./adr/0293-a-cowork-chat-room-holds-people-and-bots-and-its-meetings-keep-their-notes-in-a-meeting-page-whose-action-items-are-to-dos.md)).
- A schedule keeps a start, an optional end, its attendees (members or
  bots) and an optional chat room node; a to-do keeps an optional
  assignee (a member or a bot), the accountable participant — a member
  or a bot, the assignee by default — a status (`planned`, `doing`,
  `waiting`, `done`) and an optional due day, beside its drawer's
  properties. The assignee bot records its runs on the to-do with its
  own credential, the latest 50 kept, each a version. A member's
  schedule is what they attend, or wrote for nobody, not over yet;
  their to-dos are those not done that they are assigned or accountable
  for; the web home lists both above the root drawer, and a drawer
  shows as cards, a table, a board or a calendar
  ([ADR-0294](./adr/0294-a-schedule-and-a-to-do-are-nodes-with-fixed-fields-a-bot-assigned-a-to-do-records-its-runs-on-it-and-each-cowork-home-lists-the-persons-own.md),
  [ADR-0336](./adr/0336-a-to-do-s-accountable-is-a-participant-a-person-or-a-bot-the-assignee-by-default.md),
  `platform/migrations/000126_cowork_schedule_todo.up.sql`).
- A registered bot reads and writes the Cowork as itself, with its own
  credential, under its worker role link (`document.read` and
  `document.write`), and keeps its own drawer `.memory/<slug>`, which
  it alone writes and its owner reads, and nobody else. A body links
  `[name](node:<id>)` and mentions `[@name](person:<GRN>)`;
  `listCoworkBacklinks` answers the nodes linking one, and a meeting's
  start mails each registered bot it calls on; a to-do
  a bot writes keeps its assignee accountable, the bot itself where it
  names no assignee
  ([ADR-0295](./adr/0295-a-bot-finds-acts-wakes-and-remembers-in-cowork-through-typed-tools.md),
  [ADR-0336](./adr/0336-a-to-do-s-accountable-is-a-participant-a-person-or-a-bot-the-assignee-by-default.md)).
- A body links a node as `[name](node:<id>)` and mentions a member or a
  bot as `[@name](person:<GRN>)`, which the web console's body editor
  writes from `#` and `@` and its node screen draws as chips; each node
  lists the nodes whose body links it, read through an index of the
  IDs a body links
  ([ADR-0298](./adr/0298-a-cowork-body-links-a-node-by-id-and-mentions-someone-by-id-as-markdown-links-typed-with-hash-and-at-and-every-node-lists-what-links-it.md),
  `platform/migrations/000128_cowork_backlinks.up.sql`).
- A page, a schedule or a to-do is shared with up to 50 members or
  active bots of the sharer's organizations, those an organization runs
  itself among them, each to comment (the
  default) or to edit; an organization's page is also published at a
  public link (`/v1/published/{token}`, drawn in the console at
  `/p/{token}`) until unpublished. A
  personal page is shared through a copy the person's PC keeps here
  while it is shared, counted against their limit (100 MiB for now)
  and deleted with the last share; recipients read, comment on and
  edit what is shared with them in the console's Shared with me or,
  for a bot, with its credential. Any page exports to Markdown or
  sanitized HTML; a PDF is the HTML printed
  ([ADR-0299](./adr/0299-a-cowork-page-is-shared-with-people-and-bots-an-organizations-page-is-published-at-a-public-link-a-shared-personal-page-keeps-a-copy-on-the-platform-and-any-page-exports.md),
  `platform/migrations/000129_cowork_sharing.up.sql`).
- What is said about a page or a shared copy is conversations: a first
  comment, on words of the page or on the page as a whole, with one
  level of replies, open or resolved. The words are found again after
  every edit, and where they are gone their quote stays. A comment
  tells whom it mentions and a reply everyone else who wrote in the
  conversation, people and bots, each only where they may read the
  page; it mails nobody and wakes no bot
  ([ADR-0383](./adr/0383-a-conversation-is-held-to-the-first-and-last-character-of-its-words-its-place-is-sealed-in-its-first-comments-row-and-a-comment-asks-who-reads-before-it-is-written.md),
  `platform/migrations/000188_cowork_comments.up.sql`).

**A task of the base given to its assignee's own bot** (ADR-0467
decision 16, garam ADR-0475 decision 18). `giveTaskToMyBot` and
`takeTaskFromMyBot` take the assignee's own session, and an errand is a
row of `task_errands`, one live on a task and 50 for a person. The
routes under `/v1/me/errands` serve it beside a page's errand, and its
run reads the task, its comments and moves, and moves and comments on it
as its bot, by the errand's closed list. An errand whose owner reads
the organization's tasks no more ends as `unreadable`: at its run's next
request, as they try to take it back or act on it, and as they give
another past the 50. Its bot asks its owner and hands back, and the
owner answers. What a run writes bears the mark of outside words (garam
ADR-0481 decision 17) unless its PC said at the take that none are in
it, no later word of the run raised that, and nothing of the task bears
the mark. Its run reads the pages the task links and those under them,
each only where everybody in the task may read it, and one more only once
its owner let it. It edits, adds and comments on the first alone. The
task counts as something read: a write on a page with a reader outside
the task is refused and asked of the owner, whose question names the
task itself among its pages, by its ID and title. Cowork signs what was
written and asks the base for the bot's name. What was read and let have
stays the Cowork's
([ADR-0492](./adr/0492-the-errands-read-and-let-rows-lose-their-two-foreign-keys-with-the-tasks-errands-and-triggers-hold-what-the-keys-held.md)).

**A task given to its assignee's own bot**
([ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
decisions 9 to 11 and 16). An errand is a row of `cowork_errands` beside
the task, one live on a page and 50 for a person: which personal bot, in
which state and since when. `iam:document.write` and
`iam:document.errand` are asked of the assignee on the page,
`orgs.errands` turns errands off for the organization, and a bot's token
gives none. One that waited 7 days reads
as `stopped`, and its owner starts it again. The task given on or
finished, the page in the trash or deleted, the bot switched off or
deleted and the member suspended or gone each end it in the transaction
that did it, the last three by a trigger; the row stays, with no foreign
key. `cowork_errand_events` is its audit, in no word of the task
(`platform/migrations/000198_cowork_errands.up.sql`). An errand on a page
its owner may read no more is ended by the next request or word of its
run, and by a new errand that meets the 50. A PC's list only leaves it
out. Its owner takes one back without reading the page.

**A run of an errand**
([ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
decisions 12, 13, 16 and 17). The PC the bot's record names takes an
errand that waits, in its session, and names a key. The run has the next
number, and a token for it is exchanged only for that session, that key
and that bot. Each request with the token is read against the row
(`HearErrand`), counts as a word of the key, and is refused unless its
route is in `errandRoutes`, one closed list, its page is the errand's and
the owner may do what the route does. A run not heard for 10 minutes is
`stopped`, the end of its session ends the errand, and no later word
brings either back.

**What a run reads and writes**
([ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
decisions 13, 14 and 19). It reads the task's page and the pages under
it, and lists the latter. It makes `progress`, `wait`, `return` and
`finish`, edits those pages by their blocks, comments on them, and makes
a page under one from a title and a text alone. A move is made on the
errand's own task, never on one beneath it, and a page it writes
mentions nobody new, as its comments mention nobody. A page is served
where every reader of the task's page may read it
(`document.PageReaders`), a bot of the organization's counted by a share
alone since what every member reads it does not, and is in
`cowork_errand_reads` before it is answered: a title in a list and a
page that is written count as read, and a title left for the list's next
page does not. A write goes through the store `ErrandStore.Under`
answers, whose every transaction takes the organization's `LockMoves`,
the task's page and the errand's row, and is refused with
`cowork.errand_readers`, the errand then `asking`, where a reader of the
page written to may not read a page that was read. What the policy
service answered holds while `ErrandStamp` is what it was before it was
asked, and is asked again otherwise, a second in all, after which the
bot is told to try again later. `takeMyErrand` asks the same of the
task's page and begins a new conversation where it fails. A move, a
change, a comment and the notices of them hold the bot as their writer
and the errand's ID (`errand_id`), and their readers are answered its
name and its look as they were when it was picked, and whose it was but
in a notice, after it is deleted too. A version names a bot once, as on
the last errand it wrote on. A `return` ends the errand.

**What the bot asks its owner**
([ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
decisions 14 and 15). A run asks with `askMyOwner`, a question, a page
the errand may not read or a write that copies its instructions or a
skill, and hands back with `handBackToMyOwner`; garam asks by itself
where a write would tell what was read to who may not read it, and a new
run that would begins a new conversation instead. The errand is `asking`
from then on and its run is over. Whoever reads the task reads the
words, so they are held to what was read as a write is. The page, its
title, who would come to read it and the skill are the owner's alone,
and that the owner may not read a page asked for is told to them, as
`unreadable`, and to no bot. `cowork_errand_questions` holds each
question and `cowork_errand_answers` its one answer, both sealed.

`answerErrandQuestion` is served to the owner's own session and to no
bot's token. A press of `let` puts each page and the readers it was
shown with in `cowork_errand_pages`. A page asked for is then read for
those readers by that errand; pages that were read are let in that
conversation. A reader who is not among them has the owner asked again,
and nothing is let once the errand is over. The owner lets only what
they may read themself. A question shows 100 pages and 200 readers at
most: past that, and where the organization has more readers than the
policy service is asked about, nobody is named and `let` is not taken.
`presses` says which buttons are. Letting the whole organization have a
page holds for whoever joins it, and for no bot of it by itself.
`cowork_errand_events` keeps each `let` with its page and its readers
after the page is gone. `start_over` has the next run begin a new
conversation. A task's `mayErrand` says `not_assignee` before any other
reason, then `off`, then `forbidden`.

### Organization skills

A person writes a skill as a Cowork page, an administrator applies its
text, and a bot is served the applied text alone (garam ADR-0429).
Decided, not built: a bot makes, applies and switches a skill too, where
it and its owner may, and applying asks an administrator's role beside
`iam:bot.configure`, of a person as well
([ADR-0473](./adr/0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)).

- `createOrgSkill` is a person's, on `iam:document.write` of the skills
  page, or of the organization where the first skill is still to make
  it; a delegated token and a bot are refused. It makes a page titled
  as given, of 1 to 100 characters, under the organization's skills
  page.
- The skills page is a top page reserved as `skills`, titled `Skills`,
  made with the organization's first skill at the end of the top, one an
  organization (`000228_org_skills_page.up.sql`). Members make and move
  pages under it, nothing of another kind, read the list under it, pin
  and share it. Its name, body, values, sheet, place, live editing,
  files and the trash are refused as `cowork.reserved`. Search,
  backlinks and the agenda do not answer it. Pages under it are
  ordinary pages.
- Going back below `000228` leaves the skills page an ordinary top page
  and deletes nothing.

- Applying is a person's, on `iam:bot.configure` of the organization,
  and on reading the page. It copies the page's title, first paragraph
  and body as a new version: a link to a page or an item stays as its
  name, a link to a file or a picture as its name and is counted, a
  fenced block as it is. A first paragraph is cut at 200 characters.
  An empty title or body, a title past 100 characters, a body past
  64 KiB and a character nobody sees are refused at the application
  (`skill.text`, with the line for the body), which is the only place
  they are looked for: the page itself takes them.
- An application names the page version it was shown and the skill
  version it saw, and is refused as `skill.changed` where either moved.
  The first also names whom it is given to. At most 50 of an
  organization's skills are on (`skill.too_many`).
- Whom a skill is given to is every bot or 1 to 20 teams. A team the
  caller does not read is answered as `others`, and stays through every
  change that names teams.
- Switching off is taken whatever was seen. Switching on, changing the
  teams and taking up another version name the version seen. The page is
  not read for them, so an administrator changes what is applied of a
  page they cannot read, and is told nothing of the page now.
- The lists and one skill are answered to a person who reads the page,
  and to who may apply where a version was applied. A skill's versions
  are read by who may apply.
- A skill outlives its page: trashing, moving and purging the page
  change nothing applied. It is deleted once the page is, and not before
  (`skill.page_exists`).
- A version's name, first paragraph and body are sealed under the
  organization's space key and resealed with the pages'
  (`000230_org_skills.up.sql`). Going back below `000230` deletes what
  was applied and keeps the pages.
- A version that does not open leaves its skill in the list with no
  name and no first paragraph, which no version otherwise has, and the
  other skills as they are. Applying the page anew replaces it.

A bot is given the skills that are on and go to it, by one rule
(garam ADR-0429 decisions 5 to 8). A team gives a skill to its direct
members alone.

- `listBotSkills` and `getBotSkill` are answered to the calling bot, by
  its own credential or a delegated token of `iam:bot.read`. No action
  is asked of what it is given, and a skill it is not given is not
  found. A person is refused.
- A bot declared on a cluster is given the version in use. A bot in a
  seat is given the newest version its owner accepted that is not newer
  than the one in use, and not the skill where there is none. Any other
  bot is given none.
- The owner of a seat's bot reads the versions that wait and accepts
  them (`listSeatSkills`, `acceptSeatSkills`), each only where it is
  still in use (`skill.changed`). `GET /v1/me/bot-seats` counts them as
  `skillsWaiting`. There is no declining.
- An acceptance is of one bot in its seat. Taking up an earlier version
  deletes, in the same transaction, the acceptances of the newer ones,
  and the bot leaving the seat deletes all of its
  (`000231_org_skill_acceptances.up.sql`). Going back below `000231`
  drops what was accepted.
- A version that does not open is left out of what is listed.

An organization also takes a skill from garam's public list, and a
member reads an applied skill's text for a bot of their own (garam
ADR-0431).

- The list is read from the one address the deployment names, at start
  and hourly: over https, no redirect followed, at most 4 MiB and 20
  seconds. It is held in memory alone, so no address and no entry is a
  caller's. A read that fails leaves the last list.
- An entry is taken only where its text has the hash it says and passes
  what an applied skill does (`lib/skilltext`); any other is left out
  and only its ID is logged.
- `listPublicSkills` answers any signed-in person, 503 where no list
  was ever read or none is configured.
- `addPublicSkill` asks what making a skill and applying it ask, and
  reading the skills page. The caller names the entry, its version and
  hash, the language of the name and first paragraph, and whom it is
  given to, and sends no text. The page, the text in it and the applied
  version are made in one transaction, and what is applied is the
  list's text as it is. An entry of another version or hash is refused
  as `skill.changed`, one the organization has a skill of as
  `skill.exists`, and nothing is added from a list read more than 24
  hours ago.
- A version of such a skill carries where the text came from: the
  entry, its version and hash, author, repository, commit and licence,
  unsealed (`000235_public_skill_source.up.sql`). A version applied
  from the edited page carries it on, the hash staying the list's. An
  entry taken off the list changes nothing already added. Going back
  below `000235` drops it.
- `getCurrentOrgSkill` answers a person who reads the page of a skill
  that is on: the version in use, or the accepted one they name, and
  none past the one in use. Anything else is not found, and a bot and a
  delegated token are refused.

### How far an organization's cluster bots go

An organization says whether its bots on clusters reach the open
internet or the hosts it lists alone
([ADR-0431](./adr/0431-garam-holds-a-cluster-bots-size-and-reach-and-rewrites-the-declarations-it-holds-once.md) decisions 3 and 4).

- `botInternet` is `open`, the default, or `listed`, and `botHosts`
  holds at most 64 DNS names. Both are read with the organization and
  set on it under `iam:org.edit`. Each change is a row of
  `org_changes` with who made it ([audit.md](./audit.md)). The console has no screen for them
  yet.
- The setting is laid over a declaration as it is handed to a
  connector, never over what is stored, so the hosts a bot's own
  settings name survive both values. Under `listed` a bot is handed
  `permissions.internet: Listed` with its own hosts that are listed, or
  every listed host where it names none; where none of its own is
  listed it is handed none. A declaration that states
  `permissions.internet` itself is refused 400.
- `listed` covers every address a bot reaches. Each screen target is
  handed the listed hosts of its own alone, and a tool or service whose
  `server`, or a tool whose federated `tokenURL`, is on a host that is
  not listed is left out of what is handed. The stored declaration keeps
  them. A declaration written while the organization is `listed` is
  refused 400, naming the host, for such a tool or service that is new,
  or whose name, `server` or `tokenURL` changed from the declaration it
  replaces; one held already is taken
  ([ADR-0445](./adr/0445-a-listed-organizations-bot-keeps-the-unlisted-entries-its-declaration-already-held.md)).
  The hosts
  `GARAM_IDENTITY_ISSUER` and `GARAM_MACHINE_ISSUER` name are garam's own
  and are taken without being listed, and so is exactly the host of a
  deployment in `GARAM_APP_DEPLOYMENTS`, whether or not the
  organization has installed the app.
- A change raises the generation of each live Bot declaration it hands
  out differently and appends its `apply`, in the transaction that
  changes the organization, holding the instances a declaration write
  holds. An instance created meanwhile waits for the change, on the same
  organization lock.
- A connector built on an interface 1 release without
  `permissions.internet` refuses a `listed` bot's declaration and
  applies nothing of it.

### A person's lists of every organization

The caller's tasks, done tasks, notices, organization mail and chats
(`listMyChats`) are each read one organization at a time, eight side by
side, each within two seconds, with its own policy questions, keys and
limits ([ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
decision 7, `platform/internal/api/every_org.go`). The list as a whole
has five seconds. The process reads one part fewer at once than its
database pool has connections, so lists leave one for everything else;
waiting for a turn counts against the list's time and not the part's.

- `orgs` says of each organization the caller is an active member of
  whether it was `read`, was `slow` or was `unavailable`. One that was
  not read, a panic in its reading included, keeps nothing of the others
  back, and a list fails where none was.
- The mail from organizations the caller is not an active member of and
  the notices of copies are of no organization. They are left out the
  same way, and `outsideOrgs` says how they went. A copy whose name does
  not open is answered without it.
- `org` reads one of them alone, within ten seconds. Any other is
  answered as one that is not there.
- The next-page token holds where each organization's part ended, so one
  that was not read for a page is neither skipped nor told twice when it
  is read again. A page with no more in any other part answers no token:
  the token it was asked with, sent with `org`, reads that one again.
- A conversation of `listMyChats` is of one organization and says
  nothing of another. It names up to three of the other one's teams on
  which the caller holds `iam:group.read`, and counts the rest of those;
  a team they may not read is neither named nor counted.

### Presence and work

Members and bots show whether they are online and what each was given
to do ([ADR-0278](./adr/0278-an-organization-shows-whether-its-members-and-bots-are-online-and-what-each-was-given-to-do.md)).

- What runs a participant is a runner, and a status is what a runner
  last said while it is heard
  ([ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)).
  A runner is a member's session in the organization, a device's
  session with its PC's bots or one bot's process. What it said counts for 90 seconds after it was last heard,
  read against garam's clock, so it ends with no write; where several
  runners speak of one participant the strongest word holds, so closing
  one browser leaves another's. Every change is kept, and the same word
  within ten seconds from a runner of one participant writes nothing. A
  runner not heard for 30 days is
  deleted when a runner is made: its owner's all, and a few of anyone's.
  A cluster's bot that is moved to a new epoch or lineage stops being
  `working` there and then, and is `online` until it says otherwise.
- A member reports `online`, `away` or `offline` for themselves and for
  an active registered bot they hold `iam:bot.pc-host` on, which its
  owner holds through the bot-owner role, and for no one else
  ([ADR-0351](./adr/0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)). An active
  registered bot also reports itself with its own credential
  ([ADR-0279](./adr/0279-a-registered-bot-reports-its-own-presence-with-its-credential-and-its-page-shows-its-dot-and-what-it-was-given.md)),
  which the desktop does every 30 seconds while it runs the bot. A
  cluster bot reports itself on the machine listener under its execution
  fence ([ADR-0280](./adr/0280-an-agent-reports-its-own-presence-under-its-execution-fence-and-a-member-sets-their-notifications-from-the-web.md)),
  one bot to a report
  ([ADR-0396](./adr/0396-a-cluster-bots-status-is-reported-for-one-bot-at-a-time.md)),
  and may say `working`, with the page in hand. A bot an organization
  declares holds no fence: it reports with its bot token as DPoP, for
  itself alone, with no epoch, and no action is asked of the token
  ([ADR-0400](./adr/0400-a-declared-bot-reports-its-presence-with-its-bot-token-and-no-action-is-asked-of-it.md)).
- A PC tells all its bots in one request, `reportMyRunner`, counted by a
  revision: garam keeps the changes that follow the revision it holds,
  keeps all of them where the PC sends all, and answers the revision it
  holds. A bot the person may not report for is named and the rest is
  kept: a personal bot is their own, and on a registered one they hold
  `iam:presence.report` in its organization and `iam:bot.pc-host` on it.
  A personal bot's status is on `listPersonalBots` and in no
  organization's list.
- An entry is left out where the reader may not read who it is of:
  `iam:org.member-list` for a person, `iam:bot.read` for a bot.
  `working` is told to who asks with `states=working`, and `online` in
  its place to the rest. The page in hand and its title are told only to
  who holds `iam:document.read` on it, and never one in the trash or in
  the bots' memory.
- `streamPresence` sends the list once and then what changes, gathered
  for one second, a lease that ends included, with a comment line as it
  opens and every 15 seconds. What the reader may read is asked again each minute. A
  change is announced by `pg_notify` naming the organization alone, and
  a process follows an organization while a stream of it is open; a
  member who left, a bot that was deleted and a registration that ended
  are announced too. A caller holds at most 8 streams of a process for
  one organization and 64 for all, and one whose event is not written within ten seconds is closed. A page's title is read once
  for all who watch and held for 30 seconds, while who may read the page
  is asked of each. A process hears every channel over one database
  connection outside its pool (`platform/internal/pglisten`).
- Every member reads the organization's presence and the work items of
  any of its participants; nothing of another organization is listed,
  and a participant who left is not.
- A work item has an assignee, a title, an optional place, a state
  (`working`, `waiting`, `done`) and who gave it. Any member gives work
  to a participant; the assignee, the giver and a holder of
  `iam:bot.pc-host` on an assignee bot (its owner) move it.
- An organization lists what happened in it beyond the audit: a member
  who joined, an invitation accepted, a registered bot registered or
  ended, and mail sent, newest first, read off the tables that hold them
  and not copied (`iam:event.read`). An administrator mails every member
  the organization has at that moment (`iam:mail.send`): a subject of up
  to 200 characters and a message of up to 32 KiB of text, kept in the
  platform with one delivery for each member who is not suspended and no
  outbound email. A member who joins later does not read it, one who
  leaves or is suspended keeps what they were sent, and a member reads their own mail from every organization
  without a permission, beside what Cowork pages tell them, in the
  desktop Inbox
([ADR-0308](./adr/0308-a-member-reads-the-mail-an-administrator-sent-to-every-member-in-the-desktop-inbox-as-a-notification-and-in-a-console-screen-under-people.md),
garam ADR-0475 decision 23). The access log of every registered bot of the
  organization is one read under `iam:bot.register`, newest first with a
  limit of 100 at most
  ([ADR-0282](./adr/0282-an-organization-lists-what-happened-in-it-beyond-the-audit-an-administrator-mails-every-member-and-reads-every-registered-bots-access-log-in-one-call.md)). Owners and administrators hold the two actions; a member is
  refused with 403.
- `iam:presence.read`, `iam:presence.report`, `iam:work.read`,
  `iam:work.give` and `iam:work.update` decide; owners, administrators
  and members hold all five.

### The Store and orders

A published product is listed to every signed-in person in the Store, and
an order against it is an item at its first process plus a record
([ADR-0267](./adr/0267-the-store-lists-published-products-and-an-order-is-an-item-on-the-makers-board-placed-for-a-person-an-organization-or-a-bot.md)).

- An order is placed for the person, for an organization they belong to
  and hold `iam:product.order` in (owners and administrators), or for an
  active registered bot they own; there is no payment, and the maker
  organization is the one whose plan counts it.
- Finishing the item delivers the order with the item's content; asking
  for changes reopens both; an open order is withdrawn, a delivered one is
  not.
- The orderer reads the orders they placed, with steps and the
  conversation; the maker's organization reads the orders of its products
  with `iam:product.read` and writes with `iam:product.work`.
- An order outlives the product it was placed against, and the
  organization that made it: `makerDeleted` says so, its orderer keeps
  reading it with its conversation and files and may withdraw it, and
  nothing more is written in it
  ([ADR-0422](./adr/0422-an-organization-is-deleted-as-its-owner-was-shown-it-once-its-clusters-deleted-its-bots-and-what-others-hold-stays.md)
  decision 1).
- An order carries documents its orderer attached and files its maker
  handed over, kept as bytes in the platform's database behind
  `product.Market` and read only as downloads: at most 8 MiB a file, 10
  attached and 20 handed over an order, a name without a path
  ([ADR-0275](./adr/0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)). `turn` says whose move an open order waits for: the
  orderer's when the maker spoke last, the maker's otherwise, and none
  once it is delivered or withdrawn. A file over 8 MiB is refused with a
  413 and one of a type the platform does not take with a 415; the
  waiting files of a person are counted under a lock, so two uploads at
  once cannot pass the cap.
- **What an order asks for, its messages and its result are sealed** once
  `GARAM_SEAL_WORDS` is on, with the text of the item that carries it on
  the maker's board
  ([ADR-0480](./adr/0480-an-orders-words-stay-with-its-maker-as-who-placed-it-is-erased-and-every-copy-of-a-sealed-word-is-sealed.md)):
  an order under the space key of who placed it, a bot's under its
  organization's, and an item under the maker's. `order_key_owner` in the
  database and `keyOf` in `product/postgres` say whose it is. As that
  account or organization is deleted, `LeaveOrders` seals what stays again
  under the maker's key in the same transaction. An order is deleted once
  nobody is left to read it. Titles, names and files are not sealed.
- A registered bot works products and orders as itself, with the bearer
  of its own credential: a system policy permits it `iam:product.read`
  and `iam:product.work` and not `iam:product.manage`, an organization
  narrows that with a forbid, a bot places an order for itself and reads
  only its own, and the platform mails a process's owners when an item
  reaches it ([ADR-0275](./adr/0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)).
  A bot's delegated token reaches no order: no action of the catalogue
  names an order a bot places as itself, and `iam:product.order` is a
  person's, for an organization
  ([ADR-0374](./adr/0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)
  decision 2).
- An organization sets the limits on the orders its products receive: how
  many a calendar month in UTC, withdrawn orders included, how many one
  person places against it in 24 hours, and how many hours its bots spend
  on orders in a calendar month. A bot's time is the time an order's item
  spends at a process a bot of the organization owns, read from the
  item's moves. None is set at first and the platform sets none, so an
  organization that sets none takes every order. Placing past a limit it
  set is a 429 `resource_exhausted`, counted under locks so concurrent
  placements cannot pass. `GET` and `PUT /v1/orgs/{org}/product-limits` read
  the usage with `iam:product.read` and replace the limits with
  `iam:product.manage`
  ([ADR-0284](./adr/0284-an-organization-sets-the-limits-on-the-orders-its-products-receive-and-the-platform-sets-none.md)).
- A read of one published product answers its chain of processes and the
  maker's counts of published products, members and active registered
  bots; the listing answers neither, and filters by `kind`.
- garam's `api/openapi.yaml` (tag `product`) is authoritative for the
  routes under `/v1/store` and `/v1/orgs/{org}/product-orders`, and
  `platform/migrations/000115_store_orders.up.sql` and
  `000120_store_files.up.sql` and `000132_org_order_limits.up.sql` and `000133_org_bot_hours.up.sql` for the tables.
