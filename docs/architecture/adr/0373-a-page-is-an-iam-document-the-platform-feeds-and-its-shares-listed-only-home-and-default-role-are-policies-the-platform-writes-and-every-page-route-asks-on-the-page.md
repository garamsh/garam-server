# ADR 0373: A page is an `Iam::Document` the platform feeds, its shares, listed-only, home and default role are policies the platform writes, and every page route asks on the page

> Status: accepted; builds ADR-0356 decision 9; superseded in part by
> [ADR-0507](./0507-a-page-with-a-scope-of-its-own-hangs-from-the-organization-in-the-policy-tree-and-the-feed-shuts-a-page-before-it-moves-it-and-opens-it-last.md)
> (the order of the feed; and, not built, the lists above in decision 2
> and a page's place under its parent)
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
- Errata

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
   `listing`, to which `User`, `Bot` and `Team` gain a parent. A page
   listed only has four listings, `<page id>-<role>`, one for each role. ADR-0356
   decision 9 calls the listed group an `Iam::Group`; it is a
   `Listing` here, because `group` is a team's type. `document.read`
   is held by owner, admin, member and worker; `document.comment` and
   `document.write` by owner, admin and worker; `document.manage` by
   owner and admin. All four apply to the organization and to a
   document. A member's role holds `document.read` alone: comment and
   write reach a member through the organization's default role or a
   share.
2. **The list of a restricted page is the most anybody holds on it and
   under it.** The role a person or a bot can hold on a page does not
   exceed, for the page and each page above it that is shared only to
   those listed, the role that page's list gives them. Where they are on
   a list by more than one way, by name and through a team, the highest
   role holds within that list. It is the same whether a share comes from
   above or from below, and for the organization's default role and a
   role on the organization.

   One forbid for each restricted page holds this, `doc-listed-<hash>`
   below, with no other policy knowing of it. The entity service puts a
   principal in every listing they are on, so the highest role within one
   list is set membership; the forbid of every restricted page above a
   page applies to it, so the lowest of the lists is what is left; and a
   forbid stops any permit, one the organization wrote among them. A
   forbid for each action would say the same in three policies that are
   written one after another. This is one, whose text never changes, so
   a role that changes moves a principal from one listing to another and
   the list is never half written. The feed sends the listings of a pass
   before its shares, so a role that is lowered is held down before the
   share's permit is replaced.

   A share that gives more than the lists above it allow is taken and
   kept: the list of a page's shares answers the role as it was given,
   and `access.role`, and the `role` of what is shared with a caller, the
   role that is held. Raising the list above lets the share give what it
   says. For a bot that presents a delegated token `access.role` is what the
   token may do: the strongest role each of whose actions both the page
   allows and the token's scope names. It is `view` at the least, the page
   being in the answer, and `edit` where the token may write, though its
   scope does not name the comment.

   Policies the platform writes carry the prefix `doc-`. Every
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
     `in` the page's `Iam::Listing` of a role that carries the action.
   - `doc-home-<hash>` for a bot's home, a forbid on the home and what
     is under it `unless` the principal is the bot or its owner, who
     are the same for as long as the home is there.
   - `doc-default-<role>-<hash>` for the organization's default role,
     one permit for the members of the organization on the
     organization. View, comment and edit are the roles it takes.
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
   for a delete. A refusal a retry can clear fails the pass and it
   retries; one for good is set aside (decision 10).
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
   listed only is managed by the members of the organization whom its list
   and the list of every restricted page above it give manage, by name or
   through a team. A role on the organization makes nobody one. Turning
   "only those listed" on adds the caller with manage.

   - **The page that is changed keeps a manager.** A list that would leave
     its own page with none is refused whole, 400 `cowork.no_manager`.
   - **Taking access away is not refused for a page below.** Taking
     somebody off a list above, lowering them there, turning "only those
     listed" on above, and taking somebody out of a team go through
     whatever is under the page. A page below that is left without a
     manager keeps its own list as it is and is given to nobody. It has no
     manager meanwhile, an owner of the organization included, and has its
     managers again once the list above gives them manage or is lifted, or
     somebody joins the team. A refusal would let anyone who makes a page
     under another keep their access to that one, for a reason its manager
     cannot see; giving the page to the manager above would hand them a
     page that was kept from them, by lowering whoever holds it.
   - **A move and a team's deletion are refused** with 400
     `cowork.no_manager` where they would newly leave a restricted page
     without a manager. A move puts somebody else's page where they do not
     reach it, and a team's deletion takes the line itself off the lists,
     so nothing would bring the manager back. For that reason a team is
     not deleted either while it is the only one a restricted page's list
     gives manage to, held lower by a list above or left without a member
     as it may be. The refusal of a move tells the caller that there is a
     page under the one they move that they may not see, and neither its
     name nor how many there are. A restore only takes restrictions above a
     page away or puts it back under those it had, so it leaves no page
     without a manager; it is refused as decision 10 says.
   - **A member who leaves the organization hands on what was theirs.**
     The database goes over the restricted pages whose list gave the member
     manage, by name or through a team, from the top down, those among them
     that a list above had left with no manager. One whose list gives
     manage to nobody who stays is given a manager: the oldest owner on a
     page under no other restricted one, and on a page under one a member
     who manages that one, unsuspended before suspended, or, where nobody
     does for now, whom its list gives manage. In that last case whoever is
     given the page may only read it at first, held lower by the list above,
     and manages it once their role there is raised. It is a share whose
     `shared_by` is the organization. No other page changes hands: the page
     of a team that has no member stays as it is when somebody else leaves.
   - **The trash counts.** A page in the trash keeps its list and its place
     under the page above it, so a move is refused for it and a member who
     leaves hands it on as if it stood.

   A manager who is suspended is still the manager, and holds nothing
   until the suspension ends.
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
     principals on that list, else 400 `cowork.outside_list`. Somebody in
     a team on the list is on it, and so is a bot in the team whose owner
     is in it too, whether they are shared with or are put on the list by
     restricting the page. The cap of decision 2 holds for them. The share
     stays where they leave the team later, and the forbid of the page
     above refuses them.
   - A meeting is started, and a page it names as default parent is
     written to, only where the page is checked as any page is; an
     action item needs `document.write` on the meeting's page.
   - A stream is asked `document.read` again at each keep-alive and is
     closed when the answer is no.
   - Deleting a team that is the one to manage a listed page is 400
     `cowork.no_manager` (decision 6); otherwise its shares go in the same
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
     the pages it shuts.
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
     the page and the restricted pages under it, a trash
     `document.write`.
   - A to-do made through the deprecated node route is planned, and
     accountable to its assignee, else to its maker, as it was before
     pages (ADR-0336), so it is on the maker's agenda.

10. **What the fourth review added.**
   - A restriction the policy service refuses for good shuts its page. It
     is set aside with its code and reason, the page and every page under
     it read as entities that are not there, and the service denies an
     entity it does not hold to everyone. The request that restricted
     the page answers failure, the refusal is an error in the log and
     counted by the feed's `set_aside` gauge. Other pages, and the
     shares of the page itself, go on being delivered, so one taken back
     or lowered is taken back. The pages are fed again once the
     restriction is sent anew and taken, or is lifted.
   - A move and a restore read the restricted pages above the page again
     under the organization's lock, and refuse with
     `cowork.subtree_changed` where they are not the ones the caller was
     asked about. Setting a list, publishing, trashing and purging take
     the same lock. So does whatever changes who is in the organization, a
     team or a project, or deletes a team, a user or the organization, and
     each takes it before any row: a list marks the people and bots it
     names for the feed while it holds the lock, and those changes mark
     the same ones.
   - A public link keeps the restricted pages its page was under when it
     was made (`cowork_publications.restricted`), and answers nothing
     while the page is under another. The trash takes the links of its
     subtree back, and a restore does not bring them back.
   - Taking a column out of a page's sheet erases its values, as a
     version of each page, in the pages under it that the editor may
     write. The others keep theirs: the editor cannot see that they are
     there, so the change is neither refused nor said to have left any.
     Which pages those are is asked before the change, so the change takes
     the organization's lock and leaves alone a page whose restrictions or
     shares, or those of a page above it, are not the ones the editor was
     asked about.
     A value no column reads is not shown and stands in the way of no
     save, and it is shown again once a column reads it.
   - A copy of a personal page is read while its owner and the reader are
     both active in one organization.
   - A meeting whose page the caller cannot read is left out of the room
     whole. The action items of a meeting whose page is restricted go
     under that page.
   - Every stream reads what opened it again at each keep-alive: a
     session, a bot's credential with the bot's switch and its owner's
     suspension, or a delegated token's switches.
   - The token of a list's next page is that of a page the caller was
     shown.

## Rejected alternatives

- **Refuse a change of a list that leaves a page below without a
  manager.** It was built so until the fifth review: a co-manager's
  private page then kept them on the list above it for good.
- **Give a page left without a manager to whoever manages the page above
  it.** Lowering somebody would then be a way to read their pages.
- **Refuse a share that gives more than the lists above it.** A list
  lowered later would leave the same share in place, so the cap has to
  hold in any case, and the refusal would tell the sharer a role on a
  page above that they may not see.
- **Have the default role and the organization's role templates pass over
  a restricted page.** It was built so until the fourth review. A share
  of a page above or below is another permit, which it did not hold back.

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
- The audit log has no event for the member the database lists as a
  manager when the last one leaves; the share's `shared_by` names the
  organization, and the garam API has no event for it. The gap is for
  garam's `AuditChangeEvent`.
- ADR-0356 decision 9 says the owner sharing a bot's home with the
  organization narrows the home forbid to the memory page. No field of
  `CoworkShareList` says it, so the forbid stays on the whole home.
- A restricted page can be without a manager while the list above it, or a
  team that is empty, lets nobody manage it. Its readers read on as its
  list and those above it say, and nobody changes its list until then.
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

## Errata

- 2026-12-22 — §Decision 9 says a stream opened with a delegated token
  closes at a keep-alive "where the bot is switched off, its owner
  suspended or the device gone", taking the device's record for the
  whole of the device switch. A device is also cut by withdrawing its
  key, which left the record and the stream both standing. A stream now
  closes there too, where the desktop's session holds no key or a key of
  the cluster's instance was withdrawn since the token was issued. The
  decision stands, and the token's expiry alone closes no stream.
  A token issued before such a withdrawal, or within five seconds after
  it, opens no stream either: the opening is answered 401, and the
  caller asks for a new token once they are past. The end of a
  rotation's rollover counts as a withdrawal of the key it retired.
- 2026-12-22 — A move asked `document.write` on the page and on where it
  goes, and `document.manage` only where the restricted pages above it
  changed. A page moved under one shared with somebody gave them that
  role on it and on what is under it, so whoever held it to edit could
  raise anybody, themselves among them. A move that gives anybody a
  higher role now needs `document.manage` on the page, as sharing it
  does, and is refused with `cowork.move_gains`.
  - It is told by the shares and not by asking about each person. A
    share of the page it goes under, or of one above that, raises its
    recipient where the page's own shares and those above it now give
    the same recipient no role as high. One of a page alone is not
    counted, and nor is one to a person or a team that gives no more
    than the organization's default role. A bot does not hold that role,
    so any share gives one more.
  - A permit an organization wrote itself is no share. The policy
    service is asked whether the mover manages the page it goes under,
    so one that would raise the mover is seen. **One that raises
    somebody else is not**, and the move goes through: whoever wrote it
    gave that role on whatever is put under the page.
  - A team is compared as a team. A member who has the role by name and
    would have it through a team counts as raised, and so does one who
    holds it by a role on the organization.
  - The move compares them in its own transaction, under the lock a
    share takes.
  - A page shared only to those listed gives what its list does wherever
    it is, and at the top nothing is shared. A move that changes which
    restricted pages are above the page asks `document.manage` as
    before.
- 2026-12-22 — A question on a page may carry `reach` in its context,
  which says that it is of the page with what is under it
  ([ADR-0381](./0381-a-task-is-its-page-its-moves-questions-and-answers-are-sealed-beside-it-an-index-names-who-is-in-it-and-giving-one-shares-that-page-alone.md)
  decision 5). A deletion asks the restricted pages under the page with
  it too.
