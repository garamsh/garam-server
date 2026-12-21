# ADR 0299: A Cowork page is shared with people and bots, an organization's page is published at a public link, a shared personal page keeps a copy on the platform, and any page exports

> Status: accepted; superseded in part by
> [ADR-0356](./0356-every-cowork-node-is-a-page-whose-properties-make-it-an-item-sealed-under-a-key-of-its-own-and-a-view-filters-a-pages-children-after-the-server-opens-them.md)
> (shares within the organization, now IAM permits; publishing, personal
> copies and export stand)
> Date: 2026-12-14

Drafted for #2888, under #2460 and the owner's mockup 14 (screen `09`)
and the storage, sharing and export decisions of #2465. It adds
sharing, publishing, comments and export to the Cowork nodes of
[ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)
and to the personal Cowork that
[ADR-0290](./0290-a-personal-space-keeps-its-cowork-on-this-pc-as-markdown-node-files-in-the-organization-node-format.md)
keeps on the PC.

## Context

Screen 09 gives a page's header Message, Share and Publish, and its `⋯`
menu Export (Markdown, PDF, HTML) beside Pin and Move to trash. The
owner decided on #2465 that a personal page stays on the PC and is
shared through a copy the platform keeps while the PC is on, that
stopping the share deletes that copy, that the copy counts against the
person's limit, that a recipient reads and comments unless the sharer
lets them edit, that an organization's page may be published, that a
page exports to Markdown, PDF and HTML, and that a page never moves
between organizations. How two people's edits of a shared personal
page meet was left open.

## Decision

1. **What is shared:** a page, a schedule or a to-do outside the trash
   and the bots' memory. A drawer, a file, a chat room and a canvas are
   not. A page is shared with at most 50 people and bots, each with a
   role: `comment` (read and comment, the default) or `edit` (also
   change the body). A recipient is a member or an active registered
   bot of an organization the sharer belongs to, never the sharer.
2. **An organization's page is shared in place.** The shares, comments
   and publication are rows beside the node (`cowork_shares`,
   `cowork_comments`, `cowork_publications`, migration `000129`).
   Members read a page's sharing and export it with `document.read`
   and share, comment, publish and unpublish it with `document.write`
   (`/v1/orgs/{org}/cowork/nodes/{node}/sharing`, `/publication`,
   `/comments`, `/export`).
3. **A personal page is shared through its copy.** The first share
   puts a copy of the page on the platform (`cowork_copies`, keyed by
   the owner and the node ID on the PC,
   `PUT /v1/me/cowork/copies/{source}` over the copy's version, a write
   over another version refused with `cowork.copy_version`); sharing it
   with nobody deletes the copy, its shares and comments. The copies
   and their comments count against the person's limit, 100 MiB, the
   Free plan's, until the plans of a personal space are set.
4. **The PC keeps the copy in step while the app runs.** Every 30
   seconds, and soon after a Cowork change, it compares each shared
   page with its copy and the last state they agreed on (kept beside
   the Cowork in `cowork-shares.json`): what a recipient wrote comes
   down, merged line by line into what the owner wrote since, and what
   the page then holds goes up. Where both changed the same lines the
   recipient's text is the page's, and the owner's is the version
   before it in the page's history. A page deleted for good stops
   being shared; one in the trash keeps its copy until it is restored
   or deleted.
5. **A recipient reads what is shared with them** in the web console's
   Shared with me (`/v1/me/cowork/shared`), comments on it, edits it
   where allowed and exports it; a registered bot does the same with
   its credential
   (`/v1/orgs/{org}/registered-bots/{bot}/cowork/shared`).
   An edit names the version it read; a write over an older one is
   refused.
6. **An organization's page is published at a public link.** Publishing
   draws a random token; `GET /v1/published/{token}` answers the page
   as it is now, rendered and sanitized, to anyone, and the console
   shows it at `/p/{token}`, not indexed and with no referrer.
   Unpublishing deletes the token. A personal page is not published.
7. **Any page exports.** Markdown is the page's name as a heading over
   its body; HTML is that rendered with GitHub-flavoured Markdown and
   sanitized, a whole document with no script; a PDF is the HTML
   export, printed by the app, which the person saves as a PDF from
   the print dialog. The platform exports an organization's page and a
   page shared with the caller; the PC exports its own pages itself.
8. **Comments** are 1 byte to 8 KiB of text by a member, a recipient
   or the owner; a read answers the latest 200, oldest first.

## Consequences

- A personal page shared while the PC is off waits for it: the
  recipient's edits come down, and the owner's go up, when it is on.
- The copy keeps no history; the merge's base is the state the PC last
  agreed on, so two PCs of one owner sharing the same page are not
  supported.
- A published page is public until unpublished; its token is the only
  secret, and it changes when the page is published again.
- Nothing writes the Cowork's sharing tables through a feed trigger;
  their writes reach no feed.
