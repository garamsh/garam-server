# ADR 0507: A page with a scope of its own hangs from the organization in the policy tree, and the feed shuts a page before it moves it and opens it last

> Status: accepted, decisions 12 to 14 built
> Date: 2027-01-02

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It is the server's part of garam's ADR-0527. It supersedes
[ADR-0373](./0373-a-page-is-an-iam-document-the-platform-feeds-and-its-shares-listed-only-home-and-default-role-are-policies-the-platform-writes-and-every-page-route-asks-on-the-page.md)
in part: in decision 2, that the list of each restricted page above bounds
what anybody holds under it; the place of a page under its parent in the
policy tree; and the order of the feed.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- garam's ADR-0527: the nearest scope decides alone, a page may be open
  to more people than its folder, and only who manages a narrowed folder
  lets that happen.
- In the policy tree a page's parent is the page above it. A forbid on a
  page (`doc-listed-*`) reaches all that is under it, and a permit under
  it cannot undo a forbid, so a page cannot be wider than a listed page
  above.
- A change of scope changes several things the policy service holds: a
  forbid, listings, whose parents people are, where a page hangs, and
  permits. They are sent in passes that can be cut, and no cut may leave
  a page open to somebody neither the old nor the new scope lets in.

## Decision

### What is kept

1. **`cowork_nodes.scope`** is null where the page follows, `listed` or
   `everyone`. `listed_only` becomes a column generated from it (`scope
   = 'listed'`), so what reads it goes on reading the truth and what
   writes it fails. The list stays in `cowork_shares`. A page that
   follows has no share but a `page_only` one from before. `one` is a
   list with one member who manages and is not stored. Two columns go
   with it: `cowork_nodes.author_keeps` (decision 23) and
   `cowork_shares.from_author` (decision 24).
2. **Three checks in the database:** no `page_only` share is added; a
   share without `page_only` stands only on a page with a scope; the
   page kept for the bots' memory, a bot's home and what is under them,
   the page of the skills and a room have no scope.

### The policy tree

3. **A page with a scope hangs from its organization; a page that
   follows hangs from the page above it.** `policy_entity_state` answers
   `Iam::Org` as the parent of a page that is at the top or has a scope.
   The permits and the default role's permit are the same texts. What a
   page above is given or refused stops at a page with a scope, because
   that page is not under it.
4. **The page a scope is read from is its deciding page:** itself or the
   nearest above with a scope. `cowork_deciding_page(id)` is the one
   place this is worked out in SQL. The queries that list readers,
   managers, errand pages and the staff's pages ask it, in place of
   walking every listed page above.
5. **An organization's own policies name pages by place.** A page is
   given no scope of its own, nor moved with one, where the text of a
   policy of the organization's own names a page above it: 409
   `cowork.page_rule`. Setting, moving, a copy of a page with a scope, a
   restore to the top, which asks of the pages it stood under, and a
   seat's approval, which leaves the page out, all call the one check.
   The text is searched for each ID above; an ID found anywhere in it
   counts. Policies are read under the same lock as the change, and
   where they cannot be read the change is refused.

### Who may, and the gate

6. **The right is asked in two steps.** The policy service is asked
   `document.manage` on the page. Where it denies for want of a permit,
   or by the forbids of listed pages alone, and the page has no list of
   its own, and the caller is who made it and is allowed
   `document.read`, the change goes on. Whether it has a list is read
   again under the lock. Any other denial stands: it is a guardrail of
   the organization's. Who made it is `author_grn`, or
   `registered_bots.owner_grn` where that is a registered bot; a bot the
   organization declares has nobody. Bots are refused before either.
7. **The gate is one function in `internal/document`,** given the new
   readers and the scopes of the pages above from the nearest up, and it
   answers which listed pages the caller must manage. Setting, moving,
   publishing, restoring to the top and saving a template call it, and
   so do the two lists that mark what would be refused. "Manages" is
   read from the list of that page alone, in the transaction, under the
   organization's page lock. A listed page the caller is not allowed to
   read is given to the gate as holding nobody, and the people it lets
   read are given as people who do not read the page, so the change
   itself refuses them as the lists do. A template asks the gate from
   the page itself, its own list first. It is not asked of the policy
   service, which may be behind.
8. **New readers are worked out as people and bots,** for the preview's
   counts, and as principals for the gate. A team added is a new reader
   for the gate though each of its people reads the page today, because
   whoever joins it later would too. A move takes as new readers
   everyone the new place lets in, and the page's own list besides,
   whether or not the page's scope changes.
9. **The preview and the change are the same computation.** The stamp is
   an HMAC under a key of the server over the page, the change, the
   caller, the deciding page's state, the sorted new readers and the
   sorted pages that follow which the caller can read. The change works
   it out again under the lock and compares. Nothing of a preview is
   stored. The stamp does not cover what the caller cannot read; where
   that changed, the change goes on.
10. **The answers about a folder the caller cannot read are constant.**
    Everybody the page's own list does not name is `beyond` and every
    other place is `wider`, without the gate being asked, so that
    neither the answer nor the time it takes depends on the folder's
    list.

11. **What gives a page on the way to something else** goes by the same
    rules. Filling a bot's seat with a page among its rights gives the
    page the scope in force with that bot added, where who approves may
    change it and the gate lets them; else the right is left out and
    said so, as now. The approval is the confirmation. A task of the
    operations before ADR-0475 that goes to somebody who cannot read its
    page is refused with the words that ask to share it first; no share
    is made for it.

### The feed

12. **A pass sends in this order:** restrictions put on; who is in which
    listing, and every other entity but a page; pages; shares and
    default roles; restrictions taken off. A batch cut anywhere leaves a
    page shut for longer, never open.
13. **A page is sent after every pending page above it.** The pending
    pages above those a batch picks are read with them, pages go from
    the top down, and a batch that outgrows its limit is cut from below.
    So a page that stops being its own and follows a narrowed folder is
    under the folder's forbid before its own is taken off, though the
    folder was itself moved a moment before.
14. **A batch is read with what it sends in one statement,** which sees
    one moment. A page's place, or whether a restriction is put on or
    taken off, that was read after its mark could belong to a change
    whose other marks the batch does not hold. A change made meanwhile
    has marked its rows again, and goes with the next pass.
15. **A page is shut by a refused restriction up to its deciding page
    and no farther** (`policy_document_shut`). A change of scope marks
    the page, its restriction, its listings, the principals of the lists
    before and after, and, where either place is shut, what is under it.

### What ends with access

16. **The public link** of the page and of those that follow it ends in
    the transaction of a change that takes the page from anybody. A page
    with a scope of its own keeps its link.
17. **A page's open streams** ask again at the change's event, and at
    the keep-alive as now. What is cached by `AccessStamp` covers
    `scope`.
18. **Leaving.** `cowork_keep_a_manager` looks only at pages with a
    list. A page left with nobody who manages goes to the managers of
    the nearest listed page above it by place, and else to the owner of
    longest standing. A page that moves keeps its managers, so a move no
    longer asks for one. A team that alone manages a list is not
    deleted, as now.
19. **An owner's download** holds every page of the organization, as
    now, and names each one's deciding scope.

### Pages already there

20. **One migration, from the top down, in one transaction** with the
    organization's page lock taken:
    - a listed page: `scope = 'listed'`, its list cut to those whom the
      new list of the nearest listed page above also lets read, each by
      the lesser role. A person in a team that is listed above stays by
      name. A team stays only where the list above names it;
    - a page that is not listed, under a listed one: follows, and loses
      its shares, which let nobody in under the forbid;
    - a page with no listed page above and with shares that give more
      than the default role (for a bot, more than `edit`): `everyone`,
      with those shares and those it took from pages above;
    - any other page: follows, without shares;
    - `author_keeps` is false for a page that follows and whose author
      does not hold `edit` on it before the migration, worked out from
      the lists, the shares and the default role;
    - no entry is marked `from_author`: who manages today turns links on
      today;
    - a listed page that ends with no manager gets one by decision 18;
    - a `page_only` share stays.

    It marks every page, listing, restriction and share it touched.
21. **What the migration promises is a test over the whole database:**
    for each principal, page and action, allowed after implies allowed
    before. It runs on a made-up organization with every combination of
    two levels of listing, shares, teams, bots, page shares and default
    roles, asked of the real policy service before and after, and at
    each cut of the feed in between.
22. **Before it runs in production** the organizations' own policies are
    searched for page IDs. There must be none that decision 5 would
    refuse; where there is one, the migration stops with its ID.

### Who wrote a page

23. **`Iam::Document` has an `author`, a `User`, sent only for a page
    that follows.** It is the page's `author_grn` where that is a
    person, and `registered_bots.owner_grn` where it is a registered
    bot. It is not sent for a page with a scope, for what is under the
    bots' memory, nor where `author_keeps` is false. Three texts read
    it:
    - the forbid of a listed page passes `principal == resource.author`
      for every action but `document.manage`, where the question is of
      the page alone (`!(context has reach)`). `author` is the asked
      page's own, so neither the listed page nor another page under it
      opens;
    - one permit for an organization, written beside its default role's,
      lets a member who is the `author` read, comment and write, under
      the same condition. It asks that the person is in the
      organization's `OrgMembers`, so leaving and suspension end it with
      no mark of the page;
    - the bots' home forbid stays as it is.

    A policy's identifier has one text for as long as it is held. The
    new forbid has a new one, `doc-narrowed-*`. A restriction that is
    sent writes the new one first and then removes `doc-listed-*`, and a
    removal removes both. The service with the attribute in its schema
    is deployed before the platform that sends it. A trigger marks a
    bot's pages where its registration changes hands or goes.

    `author_keeps` is true for a new page. A change of scope and a move
    set it, in the same transaction, on every page that follows and that
    the change reaches, where its author could read the page just before
    the change or the new scope lets them read it. So nobody who narrows
    a folder takes a page from who wrote it, and an author who could
    only read their page can edit it from then on. It stays false where
    the author could not read the page and the change does not let them.
    The readers that are worked out in SQL (counts, labels, errand
    pages, staff pages) take the author from one function,
    `cowork_page_author(id)`.
24. **Management that came of having written a page is marked.**
    `cowork_shares.from_author` is set on each `manage` entry that a
    change made by decision 6's second step writes, and on each one
    written by somebody whose own management is marked. An entry a
    change leaves as it was keeps its mark. One written by somebody who
    manages without the mark has none, and neither has one from decision
    18 or from a seat. A template's maker is marked. Turning on a public
    link asks for management without the mark, on the page and on every
    listed page above: an entry of the deciding list for the caller, or
    a team of theirs, without it; or, where the deciding scope is
    everyone, such an entry or `document.manage` on the organization.
    Otherwise 403 `cowork.link_manager`.

## Rejected alternatives

- **An entity for the scope beside the page** (`Iam::Audience`), which a
  page would name while it stayed under its folder. A rule of the
  organization's on a folder would go on reaching pages with a scope.
  Every text of every page policy would change, and a page whose scope
  entity the service does not hold would be open by the organization's
  default role instead of shut.
- **The author as a listing or a share of the page.** A listing passes
  the forbid of its own page alone, and a folder's forbid cannot name
  the listings of the pages under it without a text that grows with
  them.
- **An exception in the folder's forbid** for each page with a scope of
  its own. The text grows with the folder, and a page moved or deleted
  rewrites it.
- **A new action `document.scope`.** Who made a page is a fact of the
  platform's row and would be one more entity attribute to feed, and a
  role an organization wrote before would not hold the action.
- **Asking the policy service for the gate.** It is asked about what it
  holds, which may be a pass behind the change before this one.
- **Storing a preview.** It names who would read what, would need an
  end, and says nothing the recomputation does not.

## Consequences

- A rule an organization writes on a folder does not reach a page with a
  scope under it, and decision 5 refuses to make such a page instead.
- During the minutes in which servers of before run beside the new ones,
  a change of sharing made through one of those fails, because
  `listed_only` cannot be written.
- An author who could only read their page before the migration, in an
  organization whose default role is `view` or `comment`, can edit it
  from the first change of scope or move that reaches it.
- A page is sent later than before where much is pending above it. The
  request that made the change waits for it, as it does now.
- While more marks wait than a batch holds, somebody just added to a
  list can read a page that has just left that list's folder until the
  page's own mark goes, a batch or two later. Neither change was
  answered as done by then.
- Setting a scope costs a walk of what follows the page, as a move does.

## Signs the decision was wrong

- Organizations write rules on folders often, and
  `cowork.page_rule` is met by people who did not write them.
- Changes of scope time out waiting for the feed.
- Somebody finds a page through the feed's order that neither scope lets
  them read.
