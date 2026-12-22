# ADR 0373: A page is an `Iam::Document` the platform feeds, its shares, listed-only, home and default role are policies the platform writes, and every page route asks on the page

> Status: accepted; builds ADR-0356 decision 9
> Date: 2026-12-22

Drafted by the worker building S3 of the Cowork pages plan. ADR-0356
decision 9 says access to a page is IAM alone, decided per page, and
leaves open what the schema names, how a share reaches the policy
service, which routes ask on the page and which on the organization,
and what stands in for the parts of the decision the API cannot yet
say.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **Until S2 every page route asked the organization.** `visible` in
  `platform/internal/api/cowork_page.go` answered every page, and a
  member's role held `iam:document.write`, so a page was as open as the
  organization.
- **The policy service holds entities and policies the platform feeds
  it** through the outbox (`policy_outbox`), and it keeps three kinds of
  policy: role links, guardrails and permits. A policy ID under the
  organization with a reserved prefix is the platform's alone, and no
  caller of the service may write one, as the `link-` prefix is.
- **`group` is the GRN type of a team** (ADR-0363), so a second kind of
  principal group cannot take it.
- **The API a client reads is garam's.** `PermissionResourceType` has no
  `document`, `AuditChangeEvent` has no event for a manager the platform
  listed, and `CoworkShareList` has no field that shares a bot's home
  with the organization.

## Decision

1. **The schema.** `Iam::Document in [Document, Org]` with an `org`
   attribute, GRN type `document`, and `Iam::Listing in [Org]`, GRN type
   `listing`, to which `User`, `Bot` and `Team` gain a parent. ADR-0356
   decision 9 calls the listed group an `Iam::Group`; it is a
   `Listing` here, because `group` is a team's type. `document.read`
   is held by owner, admin, member and worker; `document.comment` and
   `document.write` by owner, admin and worker; `document.manage` by
   owner and admin. All four apply to the organization and to a
   document. A member's role holds `document.read` alone: comment and
   write reach a member through the organization's default role or a
   share.
2. **Policies the platform writes carry the prefix `doc-`.** Every
   policy ID `grn:<org>/policy/doc-…` is written by the platform with
   no writer, and a write of one by a caller is refused as reserved, as
   a `link-` ID is. The service accepts a document permit or a forbid
   only from the platform's caller. The names are:
   - `doc-share-<role>-<hash>` for a share of one principal on one page,
     hashed from the page and the principal, one permit whose
     `principal` is the user, the bot or `in` the team, whose actions
     are the role's, and whose resource is `in` the page. The platform
     removes the permits of the other three roles of that pair.
   - `doc-listed-<hash>` for "only those listed", a forbid for every
     action on the page and what is under it `unless` the principal is
     `in` the page's `Iam::Listing`.
   - `doc-home-<hash>` for a bot's home, a forbid on the home and what
     is under it `unless` the principal is the bot or its owner, who
     are the same for as long as the home is there.
   - `doc-default-<role>-<hash>` for the organization's default role,
     one permit for the members of the organization on the
     organization. View, comment and edit are the roles it takes. It
     passes over a page shared "only to those listed", which is `in`
     the organization's members, and what is under one, so the list is
     the most a person holds there.
   - The four organization role templates pass over such a page the
     same way, so an owner's, an administrator's or a bot's worker role
     adds nothing to what the list gives there: an owner listed with
     edit does not manage it, and a bot listed with view does not write
     it, acting for a manager or not.
   - Each identifier has one text. A write sent again finds it
     (`AlreadyExists`) and activates it, and appends no version, which
     the service takes from no caller without a writer.
3. **The feed.** The marks are the entity types `Iam::Document` and
   `Iam::Listing` and a new `Iam::DocumentAccess` whose ids are
   `share <page> <principal>`, `restrict <page>` and `default <org>`.
   Triggers on `cowork_nodes`, `cowork_shares` and
   `orgs.cowork_default_role` raise them; the delivery pass reads their
   state with `policy_document_share_state`,
   `policy_document_restrict_state` and `policy_document_default_state`
   and sends them before it settles the marks. A write that raised
   marks answers after the service holds them, as ADR-0165 item 3 does
   for a delete. A refusal of a policy fails the pass and it retries;
   no mark is set aside.
4. **The routes ask on the page.** A route that names a page asks the
   policy service the action on that page's `Iam::Document`, and the
   organization's role gate no longer decides it. Creating a page, and
   moving one, ask `document.write` on the parent, or on the
   organization at the top. A comment and a message in a room ask
   `document.comment`. Setting shares, publishing and unpublishing ask
   `document.manage`. A tree, a view, a search, the agenda, the pins and
   the trash keep the pages the service allows `document.read` on, one
   batch of up to 1000 probes at a time, and a page's `access` is the
   role its four probes make (`cowork.RoleFrom`), with `own` read from
   `cowork_shares`. A page that is not allowed answers as `denial`
   answers for every resource, so it does not say the page exists. A
   bot that records a run holds `document.write` on the page. The bot
   memory routes, keyed by bot, keep the organization's gate, because a
   watcher of a bot is its owner.
5. **Shares.** `cowork_shares` takes a user, a bot or a team, at most 50
   to a page; the sharer may be among them. A bot is never a manager.
   `view` and `manage` join `comment` and `edit` as roles, and an empty
   role is `edit` (`cowork.ParseRole`).
6. **`cowork.no_manager` and "only those listed".** A page that is
   listed only needs a manage share to a user or a team, and a write
   that would leave it with none is 400 `cowork.no_manager`. Turning
   "only those listed" on adds the caller with manage. This is how this
   ADR reads "a page holding policy of its own" of ADR-0356 decision 9:
   a page that is only shared reaches the organization's owners and
   admins by their role and so is never without a manager. The
   migration lists the oldest owner of an organization with manage on
   every listed page that is left with no user or team manager when a
   member leaves it, as a share whose `shared_by` is the organization.
7. **The default role.** `orgs.cowork_default_role` is `view`, `comment`
   or `edit`, `edit` by default, set by `updateOrg` as
   `coworkDefaultRole`, which answers after the permit is written.
8. **What the review of the first cut added.**
   - `/me/cowork/shared` asks the policy like a page route: reading and
     exporting ask `document.read`, a comment `document.comment`, a
     change `document.write`, so a manager edits through it and a
     member who is suspended, or who the page is restricted away from,
     is refused.
   - A page under one shared only to those listed is shared only with
     principals on that list, else 400 `cowork.outside_list`.
   - A meeting is started, and a page it names as default parent is
     written to, only where the page is checked as any page is; an
     action item needs `document.write` on the meeting's page.
   - A stream is asked `document.read` again at each keep-alive and is
     closed when the answer is no.
   - Deleting a team that is the one to manage a listed page is 400
     `cowork.no_manager`; otherwise its shares go in the same
     transaction. A member's leaving locks those pages first.
   - A move or a restore that changes the restricted ancestors of a
     page asks `document.manage`; a restore to the top asks what
     creating at the top asks. Trashing or purging a page with a
     restricted page under it that the caller may not delete is
     refused, with no title in the answer.
   - Restricting a page revokes the public links of its subtree in the
     same transaction.
   - The feed sends a restriction before the entities of its pass.
   - A page the caller cannot read answers 404 as a missing one does,
     and one the caller reads but may not write 403. A tree, a search
     and a bot's wake mail name a title only for a reader.
   - The migration's way down stops with an error while a listed page
     or a view share remains, since going down would widen access.

9. **What the third review added.**
   - A bot that presents a delegated token is asked as its owner and
     as itself on every path: the page routes, the lists, the search,
     the tree, the views, the backlinks, the old node lists, the bot's
     `/shared` routes, a room's messages and the run records. One
     value, the caller, carries the bot, its owner and its scope to
     every question, and no function takes a bot's GRN alone. A page
     restricted to the bot, whose list does not hold the owner, is not
     the bot's to read.
   - A batch is cut at its limit with the restrictions first, so a
     restriction is never left for a later pass behind the entities of
     the pages it shuts. A restriction the policy service refuses for
     good is set aside with its code and reason; the entity, the
     listing and the shares of that page are not sent and stay
     pending, and the pass goes on to every other page, to every stop
     and to every removal.
   - Moving a page under a restricted page takes back the public links
     of the moved subtree in the same transaction.
   - A meeting is found by its ID, and not among the room's latest.
   - A page the caller cannot read and an ID that names none cost the
     policy service the same number of questions.
   - A stream that opened with a delegated token reads the token's
     three switches again at each keep-alive, and closes where the bot
     is switched off, its owner suspended or the device gone.
   - A subtree that is trashed or purged is deleted over the set of
     restricted pages the caller was asked about, read again in the
     delete's own transaction once every page of it is locked, so none
     is restricted or moved in meanwhile; a different set refuses the
     delete, 409 `cowork.subtree_changed`. A purge asks `document.manage` on
     the restricted pages under it, a trash `document.write`.
   - A to-do made through the deprecated node route is planned, and
     accountable to its assignee, else to its maker, as it was before
     pages (ADR-0336), so it is on the maker's agenda.

## Rejected alternatives

- **Keep the organization's role gate and add the page's after it.**
  A member could then not be refused a page by a share's absence,
  since the role alone would answer.
- **A group per page for "only those listed" under the `Group` type.**
  A team has that type (ADR-0363), and two kinds of principal group
  would share one GRN type.
- **One policy per page holding every share.** A share is then a new
  version of one text and two writers collide; one permit per pair is
  written and removed alone.
- **Extend `AuditChangeEvent` and `PermissionResourceType`.** They are
  garam's API, and a field there is a change in the specification of
  another repository.

## Consequences

- A person with no share and no role over a page is refused it on every
  route, and the page is absent from every list.
- A request that names a page is one more question to the policy
  service, and a list is one more batch.
- The audit log has no event for the owner the migration lists as a
  manager when the last one leaves; the share's `shared_by` names the
  organization, and the garam API has no event for it. The gap is for
  garam's `AuditChangeEvent`.
- ADR-0356 decision 9 says the owner sharing a bot's home with the
  organization narrows the home forbid to the memory page. No field of
  `CoworkShareList` says it, so the forbid stays on the whole home.
- `PermissionResourceType` has no `document`, so the permission check
  asks `iam:document.comment` on the organization only.
- A memory page the platform creates for a bot reaches the service
  with the next pass of the feed and not with the write that made it,
  so a read of it within that pass is refused.
- A permit under `doc-` is activated with no writer, the platform
  being the only one that writes it; the service accepts that only for
  a name under `doc-`, and any other permit still needs a right.
- Deleting an organization raises no `default` mark, so the service
  keeps the organization's `doc-default-*` policies until they are
  removed by hand.
- The policy service's Rust integration suite has one test,
  `a_denial_asked_for_a_bot_is_recorded_naming_the_bot_as_its_actor`,
  that fails on the base branch as it does here; it is not part of
  this change.

## Signs the decision was wrong

- A person with no share reads a page, a title in a list, a search hit
  or a page's existence in an error.
- A share, a team member added or removed, a move or a purge does not
  change what a reader sees by the time the write answers.
- The 1000-probe batch of a tree or a search is the slowest part of a
  request in an organization of tens of thousands of pages.
- A `doc-` policy exists that the platform did not write.
