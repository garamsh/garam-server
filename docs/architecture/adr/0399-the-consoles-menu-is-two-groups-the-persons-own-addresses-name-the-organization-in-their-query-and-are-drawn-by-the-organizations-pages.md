# ADR 0399: The console's menu is two groups, the person's own addresses name the organization in their query, and are drawn by the organization's pages

> Status: accepted
> Date: 2026-12-23

The web's part of the menu the owner decided in garam ADR-0398, drawn as
the desktop draws it: what is the person's own above, what is the chosen
organization's below. It amends
[ADR-0355](./0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md)
in the menu's entries and in what its top opens. Its other decisions
stand.

## Context

- **Every console page named its organization in its path.** Chat, Inbox
  and the person's documents are to be reached with no organization in
  front of them, and Chat and Inbox are later to show every
  organization's.
- **A menu drawn on a page of no organization still has a lower group,**
  and something has to say whose it is.
- **A browser keeps one cookie for every tab**, so what one tab chose
  would change what another shows.

## Decision

1. **The menu is two groups.** My space holds Chat, Inbox, My bots and
   My documents; Organization holds Teams, Cowork and Manage (the
   catalogue's Admin). A caller in no organization has the first alone.
   Manage is shown to everybody and lists Products to a member; Teams
   opens the organization's teams for an owner or admin and its bots for
   a member, whom the server refuses the teams page.
2. **The person's own pages have addresses that name no organization:**
   `/console/chat`, `/console/inbox`, `/console/bots`,
   `/console/documents`. Chat and Inbox list every organization's and
   name in `?org=` the one whose page is drawn; `/console/chat` with none
   goes to the chosen one.
3. **The proxy keeps every old address working, and the server's
   rewrites draw the new ones.**
   `/console/orgs/{org}/chat` and `…/mail` redirect to the new address
   with `?org={org}`, `/console/shared…` to `/console/documents…`, and
   `next.config.ts` rewrites the new addresses to the page files that
   already draw them.
4. **The chosen organization is the one last opened,** kept in a cookie
   read only against the caller's own list: an organization they left
   falls back to their first. It is written as an organization is picked
   in the menu and as a tab arrives at one, by its path or by `?org=`. A
   tab keeps the organization it was in, so another tab's choice does not
   move it: the cookie decides a page of no organization only in a tab
   that has shown none. An address naming one wins over both.

## Rationale

- **The page files stay where they are.** Moving them would change every
  route's layout for an address, and the later screens of every
  organization replace their content rather than their place.
- **The organization in the query, not a cookie,** keeps a link to a
  conversation meaning the same thing for everybody who opens it.

## Alternatives

- **Route folders under the new addresses, importing the old pages.**
  Each would need the organization layout's reads written a second time.
- **The chosen organization from the cookie alone.** A second tab would
  change what the first shows on its next click.

- **The rewrite in the proxy.** It is an absolute URL on the server's
  own host name, which is not the public one, so the server asks itself
  over HTTP, the proxy redirects the old path again, and the browser
  loops.

## Consequences

- An address of the upper group is drawn by a page whose file path says
  otherwise, which `next.config.ts` is the one place to read.
- Teams is Bots and People until the team screens replace them.
- Chat and Inbox are drawn by the organization's pages: what they list is
  every organization's, and what is opened from it is one's.
- My bots lists and does not make: a bot of one's own is made in the
  desktop program.
