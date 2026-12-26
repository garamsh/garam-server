# ADR 0363: A team is a principal that is given roles from its own page, a member sees where each role comes from, and a directory provisions people and teams by SCIM

> Status: accepted; amends
> [ADR-0309](./0309-a-registered-bot-is-a-principal-of-its-organization-that-takes-roles-through-groups-and-projects-leads-as-a-person-does-and-is-shown-with-its-owner.md)
> in part (decision 6); a team standing under another added by
> [ADR-0394](./0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)
> Date: 2026-12-21

Decision (sauce, 2026-12-21, cupa summary). A team is a unit of its
own: people and bots both belong to one, and a role or a share can be
given to it. An outside directory (Google Workspace, Microsoft Entra,
Okta) provisions its people and groups through SCIM 2.0. The work
follows the bot identity standard (garamsh/specs `bot-identity/`,
garamsh/specs#1) and
[ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md),
under which a bot acts inside its owner's permissions and a team may be
an owner. The screens chosen the same day (cupa): a role is given in
one place, a team's Access tab, and a person's page says why each role
holds, with its source.

The review this answers is the console's administration review of
2026-12-21, §5 ("what has to change to bring teams and SCIM in"), §4.4
and §4.5, with the mock-ups `access-A` (a team's Access tab) and
`access-B` (a person's sources).

## Contents

- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **A team is already an entity, and nothing gives it a role.** A
  group is `Iam::Team` in the policy service, and a user or a bot in
  `group_members` is fed with the team as a parent
  (`policy_entity_state`). Its own roles (`groups.roles`) are held on
  the team alone ([ADR-0162](./0162-a-groups-and-a-projects-roles-reach-the-policy-service-as-scoped-links-the-platform-writes-and-a-users-direct-roles-are-removed.md)).
  Giving the team a role on the organization takes a role link written
  by hand on the Permissions page: choose the kind, the team's GRN, the
  role and the organization, create it as a draft, then activate it.
  The review counted ten clicks over three screens, and afterwards the
  team list still said "Roles it grants: None", because the team does
  not know the policy names it.
- **That link is a writer's policy.** It is stored in the policy
  service under the writer's name; deleting the team leaves it there,
  naming a GRN nothing holds, and no screen lists it with the team.
- **A bot in a team takes the team's roles.** ADR-0309 made a
  registered bot a principal that "takes roles through groups and
  projects as a person does". ADR-0362 then decided that a bot acts
  inside what its owner may do, and that a decision asks the owner and
  the bot and permits where both do. That two-question decision is not
  built: today a bot is the one principal of its request. A team given
  Admin with a member's bot inside it would make that bot an
  administrator whatever its owner is.
- **Nobody can say why a member holds a role.** The answer is spread
  over the membership's role, the team memberships, the team's links in
  the policy service and the project memberships, and no route joins
  them.
- **SCIM 2.0 is what the three directories speak.** RFC 7643 defines
  the User and Group resources and RFC 7644 the protocol: `POST`,
  `GET`, `PUT`, `PATCH` and `DELETE` on `/Users` and `/Groups`, filter
  `userName eq "…"`, and the discovery documents
  `/ServiceProviderConfig`, `/ResourceTypes` and `/Schemas`. A
  directory first sets a user `active: false` and deletes them later
  (RFC 7643 §4.1.1). Entra and Okta authenticate to an application's
  SCIM endpoint with a bearer token the application issues. garam has
  no suspended member, no email on a membership, and no record of where
  a member or a team came from.

## Decision

### A. A team is given a role on the organization or a project

1. **A grant is a row of the platform's.** `group_grants` holds the
   team, the resource, the role, who gave it and when. The resource is
   the team's organization or one of its projects; the role is `admin`
   or `member`. `owner` is a person's alone: ownership is handed over
   by ADR-0241's transfer, and a team, which a directory may fill,
   never makes an owner. A team holds one role on a resource, so giving
   another replaces it. Deleting the team or the project deletes the
   grant by a foreign key.
2. **The platform writes the grant to the policy service as a link
   reserved to it.** A grant is a role link with the team
   (`Iam::Team`) as principal: on the organization, in organization
   scope; on a project, in team-or-project scope with the project as
   resource. Cedar's `principal in ?principal` reaches every user and
   bot fed with the team as a parent, so a member added to the team
   holds the role from the pass that feeds them, and one removed loses
   it from the pass that feeds them again. The policy's identifier is
   `grn:<org>/iam/policy/link-team-<role>-<hex>`, `<hex>` computed as
   [ADR-0163](./0163-the-platform-alone-writes-under-the-identifier-of-the-scoped-link-it-derives-from-a-groups-or-a-projects-roles.md)
   item 2 computes it from the role's word, the team's type and GRN and
   the resource's type and GRN. The policy service reserves the prefix
   `link-team-` beside ADR-0161's and ADR-0163's: the caller `platform`
   with no writer creates there only a link whose principal is one team
   and whose resource is its organization or a project of it, under
   that computation, and every other rule of ADR-0161 holds.
3. **The outbox carries it as a fourth link kind.** `Iam::TeamLink`'s
   id is the team's GRN and the resource's, with a space between them,
   as a member's link names the organization and the member.
   `policy_team_link_state` answers the role the pair holds, or no row.
   A pass writes the policy of the role held and deletes the other
   two, so a role changed, a grant removed and a team or a project
   deleted are one operation and no past state is read. A refusal for
   good sets the mark aside as ADR-0160 sets a member's. A write of a
   grant waits for its mark, as a membership's does (ADR-0159 item 3).
   A request that waited out the bound is answered 503
   `change_not_applied` with its change stored, and repeating it is
   safe: the same put stores the same row, a delete and a member's
   removal find nothing left to remove, and a member's addition finds
   the member in the team; each raises its mark again and waits anew.
4. **Giving and taking a grant asks `iam:policy.attach` on the
   organization**, the action that activates a role link today, so the
   people who could give a team a role by hand are the people who can
   give it here. Reading a team's grants is reading the team
   (`iam:group.read`): `Group` answers its `grants`.
   **A member added to a team that holds a grant asks it too.** A
   member of a team holds every grant the team holds, so adding one is
   giving those grants: `addGroupMember` asks `iam:policy.attach` on the
   organization beside `iam:group.member-add` on the team whenever the
   team holds a grant, for a caller adding themself, a person and a bot
   alike. Without it a writer of a team's membership alone could reach
   any role a team holds.
5. **The Permissions page no longer makes role links.** The kind is
   taken out of its New form, which says that a team is given a role
   from its Access tab. A role link written before stays a policy the
   page lists, reads and deletes, and the platform does not convert it:
   it is a writer's policy, and turning it into a grant would put a
   writer's choice under the platform's name.

### B. A team's grant reaches a bot only inside its owner

6. **A registered bot is fed with a team or a project as a parent only
   while its owner is in the same team or project.** Only an active registration is in a
   team at all: adding one refuses any other, and its ending removes
   its memberships (ADR-0351). A
   person-owned bot then holds a team's role only where its owner holds
   the same role from the same team, so a team cannot lift a bot above
   its owner, which is ADR-0362 decision 1 held for every role a team
   gives. A bot the organization declares (`bots`, `bot_declarations`)
   is owned by the organization (ADR-0362 decision 1) and is fed with
   its teams as before. The rule holds for the team's own roles
   (`groups.roles`) too, since they reach a member the same way. The
   owner joining or leaving a team marks each of their registered bots
   in it, so the next pass delivers the bot's teams anew; the owner
   joining or leaving a project does the same for the bot's projects,
   whose own roles reach it the same way.
7. **When ADR-0362's two questions are built this rule is narrower
   than the limit, and stays.** The two questions deny a bot what its
   owner may not do, from any source; this rule additionally withholds
   a team's role from a bot whose owner holds that role only from
   elsewhere. It is kept because what a member reads on the bot's page
   must be what the policy service holds, and the reason each held-back
   entry gives (decision 9) is one a person can act on.

### C. A member's page says where each role comes from

8. **`getMemberAccess` answers every role a person or a bot holds in
   the organization and its source**, joined from the platform's own
   tables in one read: the membership's role on the organization; each
   grant of each team the member is in; each team's own roles; each
   project's own roles. It is asked with `iam:org.member-list` on the
   organization, which already lists members with their roles. An
   entry through a team or a project the caller may not read
   (`iam:group.read`, `iam:project.read`) is left out, as the lists
   leave that team or project out, so the answer names none the caller
   could not otherwise see. Guardrails and permits are
   not listed: what a role permits a guardrail may still forbid, and
   the page says so.
9. **An entry a bot does not hold says why.** A team's entry for a
   registered bot is `ownerNotInTeam` where decision 6 holds it back,
   a project's is `ownerNotInProject` on the same ground, and every
   entry of a suspended member, or of a bot whose owner is suspended
   (ADR-0366), is `suspended`: the member keeps the roles and holds
   none until resumed, which `policy_entity_state` reads as it does
   the suspension's other parents. Otherwise it is `held`.
10. **The console gives in one place and explains in another.** A
    team's page has the tabs Members, Access and Settings. Access lists
    each grant with its resource, its role, who gave it and when, and
    "Give access" chooses a resource and a role and gives it in one
    step; a row's role is changed in place and a row is removed with a
    confirmation. A person's or a bot's page shows the entries of
    `getMemberAccess`, each with its source and a link to the team it
    came from. The team list's column of roles shows the grants.

### D. A team is a share's recipient

11. **A Cowork page, schedule or to-do may be shared with a team**
    ([ADR-0299](./0299-a-cowork-page-is-shared-with-people-and-bots-an-organizations-page-is-published-at-a-public-link-a-shared-personal-page-keeps-a-copy-on-the-platform-and-any-page-exports.md)).
    The share names the team, and each member reads it, comments or
    edits as the share says, while they are in the team. A bot in the
    team reads it under decision 6's rule. The share counts as one of
    the 50 recipients. Built in the third bundle below.

### E. A directory provisions people and teams by SCIM 2.0

12. **One SCIM 2.0 service provider per deployment, under
    `/scim/v2/`, answering one organization per token.** An owner
    connects a directory on the console's Directory page, which issues
    a bearer token shown once (`garam_scim_` and 32 random bytes,
    stored as its SHA-256) and the base URL. Connecting, rotating and
    disconnecting are a new action, `iam:directory.manage`, held by the
    owner role alone. A request with no token, an unknown one or a
    revoked one is 401 with RFC 7644's error body; the token is never
    accepted on any other route, and no session is accepted here.
13. **Resources.** `/Users`, `/Groups`, `/ServiceProviderConfig`,
    `/ResourceTypes` and `/Schemas`, with `filter` for `userName eq`,
    `externalId eq` and `displayName eq`, `PATCH` with `add`, `replace`
    and `remove` (RFC 7644 §3.5.2), paging by `startIndex` and `count`,
    and no bulk, sort, `/Me` or password change. The User resource
    takes `userName`, `name`, `displayName`, `emails`, `active` and
    `externalId`; the Group resource `displayName`, `members` and
    `externalId`.
14. **A User is a membership.** A created User whose primary email
    matches an account's verified email becomes that account's
    membership with the role `member`; one that matches none becomes
    an invitation mailed to that address, held under the directory, so
    the person joins by signing up from it. `externalId` and the
    directory are recorded on the membership, which the console shows
    as its source ("Directory · Okta"). A membership a directory made
    is changed by the directory alone: the console locks its removal
    and shows the source.
15. **`active: false` suspends; `DELETE` removes.** A suspended member
    keeps the row and holds no role: `policy_role_link_state` answers
    none, the member's sessions are refused in the organization, and
    their registered bots stop as a bot whose owner holds nothing does,
    under decision 6 and under ADR-0362's limit. `active: true`
    restores the role. `DELETE` is `removeOrgMember`, so the member's
    registrations end as ADR-0309 says, and the account stays. Neither
    applies to the organization's last owner, which is answered 409.
16. **A Group is a team.** A created Group makes a team of that name,
    or is linked on the Directory page to an existing team by name. A
    team a directory manages takes its people's memberships from the
    Group alone, and the console locks adding and removing those
    people. Bots are outside SCIM: a directory never sends one, a
    team's bots are added and removed on its page as before, and a
    directory's `PUT` of the members leaves them. A group gives an
    organization role only through its team's grants, given on the
    team's Access tab, so there remains one place where access is
    given.
17. **Every SCIM write is recorded** in the organization's record of
    writes with the directory as the one who asked, one entry per
    `POST`, `PUT`, `PATCH` or `DELETE`.

### F. A team as a bot's owner

18. **A team may own a bot** (ADR-0362: "a team may be one later").
    The bot's ceiling is then what the team's grants give, and the
    owner's question of ADR-0362 decision 6 is asked with the team as
    principal. That needs `Iam::Team` among the principals of the
    role-granted actions in the `iam` manifest, and is built with
    ADR-0362's two questions, not here.

### G. The order of the work

- **Bundle 1, this record's pull request:** decisions 1 to 10.
- **Bundle 2, SCIM:** decisions 12 to 17, with the suspended state
  and the source of a membership and of a team's member.
- **Bundle 3, sharing with a team:** decision 11.
- **With ADR-0362's decision for a bot:** decision 18.

## Rejected alternatives

- **Keep the role link and show it on the team's page.** The page
  would read the policy service's links by principal, a read it does
  not answer, and the link would stay a writer's policy outliving the
  team.
- **Let a directory's group carry an organization role directly**, as
  Vercel's directory sync does. That makes two places where access is
  given, the team's page and the Directory page, which is what the
  chosen screens rule out.
- **Give a team `owner`.** A directory could then make and unmake
  owners, and ADR-0241's last-owner rule would have to read teams.
- **Leave the bot ceiling to ADR-0362's two questions.** They are not
  built; a team given Admin would make every person's bot in it an
  administrator until they are.
- **Provision bots by SCIM.** A directory knows people and groups, and
  a bot's owner and limit are garam's (ADR-0362), which no directory
  schema carries.

## Consequences

- A role is given to a team on the team's page in one step, and the
  team list says what each team gives.
- A team's grant leaves no policy behind when the team, the project or
  the grant goes.
- A person-owned bot in a team holds the team's roles only beside its
  owner, and its page says when it does not.
- The policy service gains one reserved prefix and the outbox one mark
  kind; ADR-0161's rules reach both.
- Role links naming a team that people wrote by hand stay until
  someone deletes them, listed on the Permissions page.
- SCIM, sharing with a team and a team as owner are decided and not
  built; the responsibility documents say so.

## Signs the decision was wrong

- Organizations ask to give a team `owner`, or to give a team a role on
  something other than the organization and its projects.
- Owners add themselves to teams only so their bots get the team's
  roles, which would show that decision 6 is stricter than people need
  once ADR-0362's two questions are built.
- The Permissions page goes on being used to write role links naming
  teams, through its Cedar form.
- A directory's groups and the console's teams drift apart because
  people edit directory-managed teams elsewhere, which would argue for
  the manual override decision 16 refuses.

## Errata

- 2026-12-26: decision 5's line is no longer on the new-policy form, which
  keeps only what the writer chooses. A
  team is still given a role from its page's Access tab, and the rest of
  the decisions stand.
