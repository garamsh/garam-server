# Web App

What the application a person uses garam through is responsible for,
the one seam it reaches the backend through, the one it reaches a
hosted operator's control service through, and what it does not
decide.

## Contents

- What it is
- What it serves
- How it reaches garam
- How it reaches a control service
- Design system
- What a browser may do with an answer
- Writing not yet saved
- A tab of an older build
- A connection lost in the middle
- What it does not decide
- Its own toolchain and gate
- Not established
- Decisions this rests on

## What it is

Two Next.js App Router applications implement it, TypeScript strict,
Tailwind and shadcn/ui ([ADR-0009](./adr/0009-web-frontend.md)), each
on an origin of its own
([ADR-0131](./adr/0131-the-session-cookie-is-host-only-and-the-site-hands-a-sign-in-to-another-app-by-a-one-time-code.md)):
`site-web/` serves the landing page and the way in, and `platform-web/`
the signed-in application. Both build on `lib/design/`, the shared
tokens and primitives, and on `lib/platform-sdk-ts/`, the one client of
the backend they share. What follows names the console where only the
console is meant; the site's image is built from the same Dockerfile.
It is the one part of this
repository that is not Go, it carries a toolchain and a gate of its
own, and each app ships as an image a version tag publishes
([ADR-0039](./adr/0039-a-version-tag-publishes-both-images-to-the-accounts-registry.md)):
`garam/console` and `garam/site`, which also take the app's development
builds
([ADR-0134](./adr/0134-an-image-lives-at-its-publishing-repository-and-its-tag-says-what-a-build-is.md))
under a tag that is not a release version
([ADR-0071](./adr/0071-a-development-image-shares-the-release-repository-and-its-tag-says-it-is-not-a-release.md)).

It stays its own image for what each of the two holds while it runs.
This one's final stage is the Node base the build ran on
(`deploy/local/Dockerfile.web`): a shell, `wget`, and the runtime that
executes the `server.js` and the `node_modules` subset copied into it —
the local stack reaches this application's probe through that shell and
the garam processes' by running the shipped binary
(`deploy/local/docker-compose.yml`). The other image is `FROM scratch`
holding five copied paths (`deploy/local/Dockerfile`): certificates, one
account and no root, `platform/migrations/`, and the `garam` binary that
`migrate` and every serve subcommand run from.
Merging the two gives each process what the other holds — a shell and an
interpreter inside the image whose processes read the key-encryption key
that seals the message signing keys
(`deployment-contract.md` §What the binary enforces about key material),
the schema migrations
and that binary
inside the image whose process renders a browser's input — and that is
what a proposal to build and pull one image instead of two has to
answer.
[ADR-0020](./adr/0020-published-artifacts.md) §Rejected alternatives
refused a single image on that ground, and
[ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md) §Decision
leaves the two standing where it supersedes that ADR.

**This document is authoritative for what the application is
responsible for and where its boundary falls.** Five artifacts already
own things a reader might come here for, and none of them is restated:

- garam's `api/openapi.yaml` is the source of truth for every operation
  the application calls ([ADR-0004](./adr/0004-openapi-first-api.md)),
  and `platform-web/src/types/api.ts` is generated from it rather than
  written ([ADR-0019](./adr/0019-machine-openapi-spec.md)).
- [api-surface.md](./api-surface.md) describes the browser-facing
  listener as a **surface**: what admits a caller to it and what
  decides what that caller may do. This document describes the
  **client** of that surface. Where both could answer a question about
  admission or authorization, that one answers it.
- `deploy/charts/garam/README.md` is authoritative for what a
  deployment sets — `web.apiUrl` included, and for what happens when it
  is absent at runtime
  ([ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)).
- `docs/convention/stack-nextjs.md` governs how the application is laid
  out inside `platform-web/src/`: which folder holds what, and the two
  entry points a feature declares (§13. Feature entry points and file
  naming). What may import what there is
  [structure.md](./structure.md) §Boundaries and dependency direction's
  ([ADR-0094](./adr/0094-structural-rules-yield-only-to-what-a-framework-imposes.md)),
  and `platform-web/eslint.config.mjs`'s `garam/import-direction` rule
  is what fails `make -C platform-web lint` on a crossing. Nothing here
  restates a layout rule, and a question about where a file belongs is
  that file's, not this one's.
- `deploy/local/Dockerfile.web` is authoritative for what the image
  carries. `output: "standalone"` in `platform-web/next.config.ts`
  decides what the build emits; that Dockerfile decides what has to be
  copied in beside it and says what a path missing from the result costs
  at runtime.

What is left is this document's: which routes exist and what each one
is for, the single seam the application reaches garam through, and the
decisions it does not make.

## What it serves

Three parts of the interface, two public contact paths, the privacy page and the terms, and two probes,
over two origins. The site holds two of the three, the Next.js route groups `(marketing)` and
`(auth)`: a route group contributes no URL segment, so neither is in
any path. The console holds the third, `console`, an ordinary segment,
which is why every console path starts with it. Each app answers a
path the other serves with a redirect to the other's origin, keeping
the path and query, so a bookmark from before the split still lands
(`site-web/src/proxy.ts`, `platform-web/src/proxy.ts`). Both answer the
probes and the `/api/*` proxy rewrite.

| Path                        | For                                                                                                                                                                                                                                                                                                                                                                                                                | Served by | Reached by                          |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------- | ----------------------------------- |
| `/`                         | the public landing page, in the browser's language: the one sentence and Download, the desktop app's work in four steps drawn in HTML, where everything is kept, and Download again ([ADR-0454](./adr/0454-the-landing-shows-the-desktops-work-in-steps-and-says-where-everything-is-kept.md))                                                                                                                     | site      | anyone                              |
| `/login`                    | sign in — a button per provider the backend answers with, Apple's above Google's, the password form behind a link under them (shown directly where it answers none), and the way to register under all; signing in lands on the console path the visitor was sent here from, and a visitor already holding a session is sent on to it, or, where the account is being deleted, keeps the account or signs out here | site      | anyone                              |
| `/register`                 | create a password account, open to anyone ([ADR-0353](./adr/0353-anyone-registers-a-password-account-and-joining-an-organization-stays-by-invitation.md)); from an invitation link it carries the token and lands in the organization joined, says a spent one instead of the form, and without one joins nothing                                                                                                  | site      | anyone                              |
| `/register/finish`          | what a person decides whose sign-in at a provider has no account: to make one, by saying they are 14 or older, or, where their address has one already, to sign in to that and connect this way; `/login` says so where nothing is held                                                                                                                                                                            | site      | whoever proved the sign-in          |
| `/sign-in-methods`          | the ways the account is signed in to by, connected and disconnected one at a time ([sign-in.md](./sign-in.md) §Adding and taking off a way); `?add=` and `?remove=` open it on a question and change nothing, and a sign-in too old to change them signs in again first                                                                                                                                            | site      | signed in                           |
| `/abuse`                    | where to report phishing, malware or other abuse on `garam.run`, the domain serving what users and bots make; it names `security@garam.sh` and the answer time                                                                                                                                                                                                                                                     | site      | anyone                              |
| `/privacy`, `/privacy/ko`   | what garam keeps about a person and an organization, why, and how it is deleted, read from what the server stores; English and Korean, linked from the landing's and the sign-in pages' footers                                                                                                                                                                                                                    | site      | anyone                              |
| `/terms`, `/terms/ko`       | what garam is and how its accounts and organizations work, the same way, with no legal wording garam has not settled (#128)                                                                                                                                                                                                                                                                                        | site      | anyone                              |
| `/.well-known/security.txt` | the RFC 9116 contact file, a static file under `site-web/public/` naming the same address, with an `Expires` a person renews                                                                                                                                                                                                                                                                                       | site      | anyone                              |
| `/console/*`                | the signed-in application                                                                                                                                                                                                                                                                                                                                                                                          | console   | a visitor carrying a session cookie |
| `/device`                   | the page `garam login` names ([ADR-0120](./adr/0120-a-person-signs-the-cli-in-by-the-device-grant-and-holds-a-server-side-session-as-a-bearer.md)); it forwards to `/console/device` with the code it was given, as `code` or RFC 8628's `user_code`                                                                                                                                                               | console   | anyone                              |
| `/healthz`, `/readyz`       | the two probes, spelled as every other process spells them ([ADR-0023](./adr/0023-web-probes.md))                                                                                                                                                                                                                                                                                                                  | both      | anything that can open the port     |
| `/api/*`                    | the same-origin proxy rewrite onto the browser-facing listener ([ADR-0009](./adr/0009-web-frontend.md))                                                                                                                                                                                                                                                                                                            | both      | the browser                         |

Search engines are answered by each origin in its own way. The site
serves `/robots.txt`, which lets every page be crawled, and
`/sitemap.xml`, which lists every page the build found under
`site-web/src/app/`, since the site has none behind a sign-in; the
legal version that redirects on the day of the request is left out
(`site-web/src/app/sitemap.ts`). Each page names its canonical address,
its description and its share picture
(`site-web/src/lib/page-metadata.ts`), under the origin the site is
told it is served on. The console is indexed nowhere: every answer of
it carries `X-Robots-Tag: noindex` (`platform-web/next.config.ts`), a
published page's among them
([ADR-0299](./adr/0299-a-cowork-page-is-shared-with-people-and-bots-an-organizations-page-is-published-at-a-public-link-a-shared-personal-page-keeps-a-copy-on-the-platform-and-any-page-exports.md)),
and it serves no `robots.txt`, since a crawler kept from a page never
reads its header.

The sign-in page asks `/v1/auth/providers` at runtime and renders a
provider button only for a name it answers with, so a build cannot
offer a door the backend would answer 404 for
(`site-web/src/app/(auth)/login/page.tsx`, reading through
`site-web/src/features/auth/api/list-providers.ts`). Where it answers
with a provider, the buttons come first and the password form is behind
a "Sign in with password" button under them, as wide as they are and
revealed on the same page, so
an account that holds only a password can still sign in; the link to
`/register` is left off (#2460 §9, #2604). A deployment that
registers none, and a read that fails, yields no names, so the password
form stays the way in. Which ADR holds that decision is open
(§Not established).

The landing, `/download`, `/login`, `/sign-in-methods` and what is
under `/register` are in the
browser's language, Korean or English, and the privacy page and the
terms in their address's. The landing and `/download` are served at
`/en` and `/ko` before them as well, in the language named, and every
address of a page names the others in `hreflang`
([ADR-0443](./adr/0443-the-landing-and-download-pages-have-an-address-per-language-and-their-own-address-still-follows-the-browser.md)); the site's proxy resolves it per request
and the root layout writes it to `<html lang>`
([ADR-0361](./adr/0361-a-screens-one-filled-button-takes-no-colour-and-the-site-speaks-the-browsers-language.md),
`site-web/src/proxy.ts`). `/download` leads with one command per
system that registers garam's package repository and installs the app
(garam's ADR-0376; `site-web/src/features/releases/repository.ts`), the
system taken from the browser's own name where it gives one and Debian
and Ubuntu otherwise, with the release files folded under it. The
repositories appear with the first release tag, so the command is shown
only while `https://dl.garam.sh/garam/rpm/garam.repo` answers 200,
asked by the server and kept five minutes; otherwise the page is the
file list, the newest release first, a button per package format, and
the earlier ones folded.

The help page, `/help` in English and `/help/ko` in Korean, says what
to try when a sign-in to an AI or a bot's answer fails, and where to
write. It is served only where the deployment turns it on
(`GARAM_HELP_PAGE`), and the console's bar links it on the same
setting, so the two appear together. The app opens it at a heading, so
a heading's id is not renamed (`site-web/src/app/help/`).

A signed-in visitor belonging to no organization, as a new account
does, meets on `/console/orgs` the two ways into one side by side:
create one (`/console/orgs/new`), or paste the invitation link someone
sent, whose token alone is carried to `/console/invitations/{token}`
(`platform-web/src/app/console/orgs/_components/join-by-invitation-form.tsx`).

`/console` opens the home of the caller's only organization, else of the
one last opened where they still belong to it, and the list of
organizations only where neither is known
([ADR-0455](./adr/0455-a-signed-in-visitor-opens-on-an-organizations-home-and-home-draws-three-groups.md);
`platform-web/src/app/console/_components/chosen-org.ts`).

The console's structure is `Organizations → organization → section`,
carried by one 240 pixel sidebar over every `/console/*` route
([ADR-0011](./adr/0011-console-shell.md), its rail and list column of
[ADR-0260](./adr/0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
replaced by [ADR-0355](./adr/0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md); `shell-sidebar.tsx`).
Its top is the chosen organization: its tile and name open its first
page, the control beside them the caller's organizations with the
current one checked, and a + joins or creates one. Under it a search
field opens the command palette, its shortcut shown. Its foot holds the
account by name (Sessions, Sign out), the Store and the app's settings
(theme, language) (`user-menu.tsx`). Between them the menu is a tree in
two groups
([ADR-0399](./adr/0399-the-consoles-menu-is-two-groups-the-persons-own-addresses-name-the-organization-in-their-query-and-are-drawn-by-the-organizations-pages.md),
the web's part of garam ADR-0398): My space, with My documents and
Skills, and Organization, with Teams, Cowork and Admin, which a caller
in no organization does not have. Teams holds Bots and People; Admin
lists Products to a member and every section to an owner or admin. The
person's own pages name no organization in their address; `proxy.ts`
redirects `/console/shared` to `/console/documents`, and
`next.config.ts` rewrites that to its page file. On a page of no
organization the menu's lower group is the one this tab was last in,
else the one a cookie says was last opened, else the caller's first.

The web holds no chat and no My bots (garam ADR-0476): they are the
desktop's and the phone's. `/console/chat`, an organization's `/chat`
and `/console/bots`, with any query, redirect to `/console/in-app`
(`next.config.ts`). Their API stays, for the apps.

**Not built:** team screens in the place of Bots and People (garam
ADR-0398).

The web draws no task and no Inbox
([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
decision 21, garam ADR-0475 decision 23): they are the desktop's and the
phone's, and so is the mail an organization sends every member, as a
notification ([ADR-0308](./adr/0308-a-member-reads-the-mail-an-administrator-sent-to-every-member-in-the-desktop-inbox-as-a-notification-and-in-a-console-screen-under-people.md)).
`/console/inbox` and an organization's `/mail` redirect to
`/console/in-app` (garam ADR-0476 decision 4), which says the screen is
in the app and how to get it. Home
belongs to no entry and is reached by the
organization's name ([ADR-0455](./adr/0455-a-signed-in-visitor-opens-on-an-organizations-home-and-home-draws-three-groups.md)). No floating Chats sits over the page. Documents is no
entry and no route: its documents are Cowork pages, canvases and drawers
([ADR-0300](./adr/0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md)),
and a canvas is edited in Cowork with the desktop's Excalidraw editor
(`_components/cowork/canvas-editor.tsx`,
[ADR-0285](./adr/0285-the-console-edits-a-canvas-node-with-the-excalidraw-editor-the-desktop-uses-and-saves-it-over-the-version-it-opened.md)).
The Cowork home and the pages shared with a person are the shared home
(`_components/cowork/cowork-home.tsx`, `shared/shared-documents.tsx`,
[ADR-0416](./adr/0416-the-cowork-home-lists-what-changed-last-asking-of-a-bounded-number-of-pages.md)): one
list by day of the pages that changed last, each with the page above and
who changed it; a list that stopped before reading all says so and offers to
find a page. The caller's schedules and to-dos open from the command
palette, under their group's name. The menu's files row opens every page
of the organization that keeps a file, drawn as the same list
(`_components/cowork/cowork-files.tsx`): the screen reads one answer of
`files` and reads on, over `/reads/cowork/listFilePages`, only where it is
asked to, so an answer that holds no readable file but carries a token is
offered to read on and not said to be empty.
Cowork's screens are the ones `lib/design/src/cowork` draws for every
app (garam ADR-0370), over a port the console implements on the server's
page family
(garam ADR-0363):
`src/features/orgs/api/cowork-port.ts`, mounted by
`_components/cowork/screen.tsx`. The port holds each body's lines and
their IDs between reads, since a Markdown body carries none. It follows
an open page's live stream and reads the page again when the stream says
it was written, when the stream ends and every fifteen seconds for what
it does not tell of; without the stream it reads every five seconds. The
server asks every five seconds whether the stream's reader may still read
the page, and ends the stream where they may not. A read answered 403 or 404 closes
the page: it leaves the screen and the port, and what was written on it
and not kept is shown once, to copy or discard
(`_components/cowork/closed-page.tsx`); any other failed read is tried
again. A page lost after it was left says the same where its route answers
not found or refused, to the tab that still holds the writing. A page
shows its collection where a page is inside it or someone put a view on
it: the server answers every page with a sheet, whose untouched table says
neither. It lists the properties that have a value and offers the others
to add. A file dropped or pasted on it is not taken, and it says so. A role
on a page is the one the server says the reader has there (`access.role`); the
share list says what was given. A page's comments are the shared
screens' over `cowork-comments.ts`, on an organization's page and on one
shared with the person, whose lines the shared editor draws read only,
in the browser alone: the server draws a wait. The shared page's head,
its editing and the person's role follow the five-second read, and what
is being written stays. `@` there offers the person and the page's
owner. `?comment=` opens either page at a conversation
(`_components/cowork/links.ts` builds the address). Where the server
refuses the first read with 404 or 403 the console shows no comment, and
the bubble the shared header always draws opens nothing; any other
refusal the screens say. A comment sent and not answered is not posted
again before the conversation is read for it (`cowork-sends.ts`). A
reply not yet sent is kept in the browser until sign-out, and not where
the session could not be read. The web offers no task to make, and a page that was one is a page: the
tree and the top pages are asked for without them and a page picker
leaves them out, as the desktop's do, while search, pins, backlinks and
the trash hold them. The console asks no bot to write, and its screens
offer none to ask. What a person may
do to a page, the console takes from that page's role alone; the
organization's `iam:document.write` decides only who is offered a new
page at the top and the pin. One port for each person and organization
stands for as long as the tab does (`_components/cowork/ports.tsx`), so
what the server has not kept outlives the route: the tab asks before it
goes, and a sign-out or another person's sign-in drops it. Writing the
server has not taken is also kept in the browser, through a closed tab
(ADR-0440): `src/features/orgs/api/cowork-drafts.ts` is the screens'
draft store over IndexedDB, set on each person's port, and seals each
record with a key held in memory alone, asked of the server for the
person and the organization. Each load of the console deletes what
another account left and what is past seven days
(`_components/cowork/ports.tsx`), a sign-out ends the session once the
rest is deleted (`_components/sign-out.ts`), and the Cowork home lists
the pages that hold unsaved writing, to open or discard. The port takes
a page's own access as read for a minute, and sends back with a grant
whether it stops at its page. The list column marks a shared row from
the tree's `access.own` and reads no share list; the screen reads the
open page's and, where it takes its access from above, that one page's.
What the browser reads as a screen opens, or again while it is
open, it asks with a same-origin GET of `/reads/cowork/<name>`, so the
reads go out side by side: the names, Cowork's, teams', seats',
skills' with the skill library's, and the menu's among them, are listed in
`features/orgs/api/cowork-read-table.ts`, and each runs for the session
cookie. Parts of a screen that ask for one read while it is under way
share its answer. A read that needs nothing from another's answer is not
sent after it: the Teams screen asks how members stand beside its own
read and their lines as soon as that read names them.
Writes stay Server Actions, which a browser sends one
at a time; a read asked for while a write is out is sent after it, for
sixteen seconds at most, except the report that a person is here, which
holds nothing back. Search stays a Server Action too, so that its words
are left in no access log. A call for a page waits fifteen seconds at
most. Beside the screens are the web's own public link address and
backlinks; its favourite is an item of the page's ⋯ and its export one
at the foot of the Share dialog, of the ⋯ where the page is not shared,
and a to-do is done from its status row. Whether a page is read wide is
kept in the browser for the person and the page and never written to it,
and so is whether a folder is looked at as cards or a list
([garam ADR-0440](https://github.com/garamsh/garam/blob/eb7b15fe954e8c199b16935c7a5f82b34d4d9a46/docs/architecture/adr/0440-a-folder-opens-as-cards-that-draw-what-is-in-them-on-the-screen-that-shows-them.md)).
A card of a page inside shows its first words, read by the page's GET
once the card is on screen.
The Cowork's pages and lists, teams and skills are
drawn again from the tab's memory when gone back to and read anew
behind, and that memory is dropped on a loss of access, at signing out
and where the organization changes
([ADR-0442](./adr/0442-a-screen-shown-before-is-drawn-again-from-the-tabs-memory-and-read-anew-behind.md)).
A page's view and its open history are in its address.
The top folders are the parts of the Cowork menu. Their order, which are
folded or hidden, and the person's favorites are that person's
preferences in the organization, read and patched at `/me/preferences`
(`_components/cowork/menu.ts`); until they have favorites of their own
the organization's pins are shown, and the favourite in a page's ⋯ writes
theirs, never a pin. A page dropped or sent under another page is first
previewed: where who may see it would change, the console asks before
moving it and sends the preview's `stamp` with the move
(`_components/cowork/tree-column.tsx`).

A copy of a page is made from its row in the tree or by Ctrl+Alt+D, the
tree's waiting for what is written on the open page to be kept. The port
reads times in the browser's own zone from the first, so drawing the
page again in that zone opens nothing a second time. A page
is drawn without waiting for its tree, the slowest of its reads: the page
above it is read with it, for the properties it gives, and a tree that
could not be read is said over the page. A schedule's time,
and the calendar day it stands on, are
read in the reader's zone: the console writes the browser's IANA zone to
the `garam-tz` cookie and draws the page again, and a server page reads
it (`src/lib/time-zone-server.ts`), UTC until the browser has written
it. A write's dialog opens on its first field, sends on Ctrl+Enter, and
asks before Escape or Cancel drops what was written; dialogs, the
palette and the menu sheet dim the page and open
in 120 ms, which `src/app/overlays.css` is authoritative for. A menu
click keeps the screen on show: the organization's sections, Home and
the store have no loading boundary, a console link prefetches its route
whole on intent, and `_components/refresh-behind.tsx` reads each screen
again once it opens, at most once a minute on the remembered screens
below; a detail page and a Cowork page keep a
skeleton in their own shape. A
screen's title is 28px at 700 (ADR-0358). Each entry's
row opens its page, and the one entry that holds the page on screen is
unfolded, no other
([ADR-0384](./adr/0384-only-the-menus-current-entry-is-unfolded-and-a-chat-is-a-pane-whose-messages-alone-scroll-with-a-face-on-every-bot-and-the-reason-no-answer-came.md)).
One row, the page's own, is marked (ADR-0355;
below 768 pixels the sidebar is a sheet behind a button in a top bar). `shell-menu.ts` places
each section in an entry: Bots holds Bots and Registered bots, People
holds Members and Products holds Products.

The screens that manage the organization are the garam console's
([ADR-0466](./adr/0466-the-screens-that-manage-an-organization-are-the-garam-console-a-menu-apart-from-the-work-apps.md)),
drawn for who manages it in a frame of their own instead of the
sidebar and top bar above
([ADR-0474](./adr/0474-the-garam-console-has-a-frame-of-its-own-and-is-in-english-until-a-person-chooses.md);
`_components/frame/`, `src/styles/console.css`): a dark bar with the
company's mark, the organization, the search and the account; a menu in
words in three groups, declared in `frame/sections.ts`; and the
breadcrumb above the page, which on a permission rule's page ends with
the rule's name, as that page reads it. The bar's search lists members, teams, rules,
bots and projects, and `/` goes to it. A section with no row of its own
marks another's: People, Projects and Registered bots mark Members. A
pressed row is marked at once and a screen's loading skeleton shows
after 300 ms. Below 768 pixels the menu, with the organization at its
head, is a sheet the bar opens. An organization's screens drawn with the
shared settings boxes take the frame's whole width there; a person's own
settings keep their column.
A member who manages nothing is offered no console and finds the
organization's products in the settings. The
org-scoped sections are declared in one place,
`platform-web/src/app/console/_components/navigation.ts`, where
`CONSOLE_SECTIONS` names the
actions each section's lists are read under; adding a section is an entry
there, a place in `shell-menu.ts` and a route folder. Chat,
Products and the Store are not entries: the platform has no API for them
(§Not established). Overview's Recent lists the audit's records with the organization's
events, and its header mails every member ([ADR-0282](./adr/0282-an-organization-lists-what-happened-in-it-beyond-the-audit-an-administrator-mails-every-member-and-reads-every-registered-bots-access-log-in-one-call.md)).

The Teams screen, the skill list and the skill library draw what they
last read while they read it again, so one opened again is there at
once. It is held in the tab's memory alone, under the signed-in person
(`_components/held-account.tsx`): another person named by the shell, a
sign-out, or a loss of access (ADR-0442) leaves none of it.

A list is left out of the menu and the palette where the server
denies the caller every one of its reads. The organization's layout
asks once for every section, in one permission check
(`platform-web/src/app/console/_components/org-shell-read.tsx`), and the
column leaves it out. Until the
answer arrives, or where it never does, every section is listed. A
section whose entries each have a page of their own declares it there
too, and People, Bots, Teams, Projects, Connectors and
Permissions do: `…/people/{person}` is a person's page, `…/projects/{project}` a
project's,
`/console/orgs/{org}/teams/{team}` is a team's page, drawn by the
Teams section's layout so that moving between the list and a team keeps
what was read, `…/agents/{agent}` is a bot's, `…/agents/new`
makes one, as the Bot side of `…/members/add` does where a cluster of
the organization hosts bots, and `…/agents/declare` sends a saved
link there,
`…/connectors/clusters/{operator}` is
an operator's, with no create page because `new` is a valid operator
identifier
([ADR-0074](./adr/0074-an-operator-carries-a-name-and-description-and-the-console-gives-it-a-page-of-its-own.md)),
and `…/connectors/clusters/{operator}/connect` is that operator's
setup; below
an operator, `connect` and `keys` are reserved for its own pages, which
sit under the identifier and so take none,
`…/connectors/services/{app}` is a connector's page and
`…/connectors/services/{app}/{instance}` one of its instances
([apps.md](./apps.md), ADR-0192), the one section whose entries have
entries of their own,
`…/connectors/mail-domains/{domain}` is a mail domain's, by the
identifier garam minted, since a name that ended may be connected again,
and `…/permissions/{policy}` is a policy's.
On such a page the column keeps the section's entry open and its row
marked, and the page names the entry itself
([ADR-0072](./adr/0072-the-console-presents-a-group-as-a-team-with-a-page-of-its-own.md)).
The console has no breadcrumb but the one the shared Teams screen
draws on a team's page: the column's "‹ name" row is the way back.
garam keeps no template of its own, so none has a page (ADR-0117).

The shell's links prefetch on intent, not on sight. The column's
sections are `IntentLink`s
(`platform-web/src/app/console/_components/intent-link.tsx`), which
prefetch a route once the pointer rests on the link, it takes focus, or
it is touched. Next.js prefetches every visible link by default, and on
a console page the shell's links were most of its server work: measured
against the built app, 19 prefetch renders per page view, against 3.5
once the shell prefetches on intent (#1209). The cost is a link followed
with no intent shown first, which waits for its render after the click:
one server render and one round trip. A list of documents is as long as
its page, so a link to one is an `IntentLink` wherever it stands, as
are the rows of Home. Other links in a page's own content keep the
default.

The rest of the shell, and where each part is decided:

- **The organization switcher** names the caller's role in the
  organization on screen. That organization's layout reads it from its
  members list behind `<Suspense>`
  (`platform-web/src/app/console/_components/org-shell-read.tsx`), so no
  page waits on it, and a refused or unanswered read shows no role.
- **The command palette** has no control on screen; it opens on ⌘K,
  Ctrl+K or, outside the console's frame, `/`
  (`platform-web/src/app/console/_components/command-palette.tsx`). It
  finds the organization's people, bots, teams and projects
  by name once something is typed and typing rests, through a Server
  Action that asks garam's `searchOrg` then and answers five of each
  kind with a link to the list for the rest
  (`platform-web/src/features/orgs/api/search-org-objects.ts`); no page
  load reads them for it. It also reaches the rows the menu holds for
  the caller, read from `shell-menu.ts`, the page's actions, the
  caller's organizations and the theme.
  `.` opens it on the page's actions alone, each with its consequence in
  one line: a confirmation dialog given a `command` lists itself while
  its page is mounted, and choosing it opens that dialog.
- **The theme** is system, light or dark, chosen in the user menu or
  the palette and kept in the browser alone.
  `platform-web/src/lib/theme.ts` applies it before the first paint, so
  a dark page is never served light first.
- **A failure below the shell** renders
  `platform-web/src/app/console/error.tsx`, which says what happened in
  words and offers the error's digest as a reference, never the thrown
  message. A screen whose connection was lost says that, and is read
  again by itself once the connection is back. `notFound()` and any console address no route serves render
  `platform-web/src/app/console/not-found.tsx` inside the shell.

What a section can do differs, and the difference is the state of the
API behind it rather than of the console:

| Section          | What the console does with it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Home             | **On Roster.** What waits for the caller in the organization and what happened there ([ADR-0455](./adr/0455-a-signed-in-visitor-opens-on-an-organizations-home-and-home-draws-three-groups.md)), with no sentence over its parts that would repeat them ([ADR-0354](./adr/0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)): beside its name, how many bots and people it holds; then two groups read side by side, each drawn when its own reads answer and each row opening the thing. "Your turn" holds the to-dos due by today and the next one (`cowork/agenda/assigned`) and today's meetings not yet over (`cowork/agenda/scheduled`), at most five rows under the count of all, meetings past the two earliest taking only those the rest leaves free; "Recent documents", the three pages or files that changed last (`cowork/pages?recent=true`). An empty group is left out, and with nothing in any the organization's name and its counts stand alone; a read refused holds nothing of the caller's, and one not answered is said and never taken for nothing. `platform-web/src/app/console/orgs/[org]/(home)/_components/read-home.ts` is authoritative for what each group counts                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| Groups and leads | **On the design system.** The organization's groups, presented as teams ([ADR-0072](./adr/0072-the-console-presents-a-group-as-a-team-with-a-page-of-its-own.md)): the list and a team's page are the screen `lib/design/src/teams` draws for every app (garam ADR-0402), over a port the console implements in `src/features/orgs/api/team-port.ts`, mounted by `teams/_components/team-screen.tsx`: it lists the teams, creates, moves, renames and deletes one, and adds and removes people and bots. `…/teams/{team}/access`, reached from the team's menu, holds its access: it lists the roles the team gives everyone in it on the organization or a project, with who gave each and when, and, where the server does not deny `iam:policy.attach` on the organization, gives one in one step, changes a role in place and removes one after a confirmation ([ADR-0363](./adr/0363-a-team-is-a-principal-that-is-given-roles-from-its-own-page-a-member-sees-where-each-role-comes-from-and-a-directory-provisions-people-and-teams-by-scim.md))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| Work             | **In the console's frame.** What the organization's bots do together, under `…/work` (garam ADR-0490): the tasks that wait for a person (`listWorkWaiting`), the one that waited last first, and each bot with its state and how many tasks it finished in 30 days (`listWorkBots`). A row the server names no task of says "Not shared with you" and no more. Every member reads it: the console has it at the top of Bots, and the member's menu under Teams. A bot's own page lists what it finished (`listBotFinishedTasks`) on its Overview                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| Registered bots  | **On the design system.** The personal bots members registered with the organization under `…/registered-bots` ([ADR-0251](./adr/0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md) is the handshake, read from `listBotRegistrations`): active ones in one list and applications in another, each row with its owner, its state, its isolation and an isolation change since it was accepted; the bot runs on its owner's PC, which the console says in its own words. A registration's page shows its SOUL, which only its owner and an administrator read (another member is answered 404), and, where the server does not deny `iam:bot.register`, accepts the SOUL version shown (a SOUL revised since is refused by the server), refuses an open application, or ends an active registration, each from a dialog naming the act, and gives its owner the end of an active registration, which tells them the bot and its memory stay with them ([ADR-0309](./adr/0309-a-registered-bot-is-a-principal-of-its-organization-that-takes-roles-through-groups-and-projects-leads-as-a-person-does-and-is-shown-with-its-owner.md)); The page is in Korean or English by the language the person chose in the app settings menu, else the browser's, which its first choice, Browser language, returns to by forgetting the choice, else English ([ADR-0256](./adr/0256-platform-web-takes-its-language-from-one-cookie-then-the-browser-and-words-its-screens-from-one-catalogue.md)); the shared components (data tables, copy and secret controls, action dialogs, the not-found and unreachable notices) and the control service's refusal sentences word themselves from the same catalogue, a client component reading the language from the root layout's `LocaleProvider`; the other pages are in English alone until #2793 moves them. An organization asks no member for a bot (garam ADR-0335). A list the caller is refused or the server did not answer is said, never shown as empty. An active registration's page says where each role the bot holds comes from, and marks a team's role held back while its owner is not in that team, and a project's while its owner is not in that project (ADR-0363)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| Products         | **On the design system.** An organization's products under `…/products` ([ADR-0266](./adr/0266-an-organization-keeps-products-with-processes-and-a-board-of-items-and-shows-a-promotion-in-the-store.md), read from `listProducts`): a list with the items open on each and whether the Store shows it, and, where the server does not deny `iam:product.manage`, a dialog that makes one with its manager. A product's page has Work, a column per process with its owner and the items in it (Working, Waiting, Done), each open item handed on to a process that follows or finished where none does, and a process added with its owner and what follows it; Orders, the orders the product received with their state, request and result ([ADR-0267](./adr/0267-the-store-lists-published-products-and-an-order-is-an-item-on-the-makers-board-placed-for-a-person-an-organization-or-a-bot.md), read from `listReceivedOrders`; each opens its own page with the steps, the conversation and the maker's reply); and About, the title, short intro, introduction and cover the Store shows and the switch that shows it there, which the server refuses until a promotion and a process exist. The words are in the ADR-0256 catalogue in English and Korean. A list the caller is refused or the server did not answer is said, never shown as empty                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| Members          | **On Roster.** The organization's people, apart from its bots ([ADR-0116](./adr/0116-people-and-agents-are-listed-apart-under-organization-and-a-page-explains-only-what-is-not-self-evident.md)), each with their role, filtered by team, kept in the address. The chosen people, offered once rows are selected, or one row's, are added to a team, one request each since garam takes one member per request, offered only for the teams the server does not deny, asked in one check. Adding a member is the header's one action, kept there inactive with the reason where the server denies both kinds, and opens `…/members/add`, one form that asks Person or Bot first; `…/members?invite` goes there ([ADR-0487](./adr/0487-a-member-is-added-on-one-page-which-shows-the-invitation-link-it-made-until-the-page-is-left.md)). A person ([ADR-0006](./adr/0006-invitation-tokens.md)) is invited as Member unless another role is chosen, and the form copies the link it made and shows it beside its own Copy with no acknowledgement, since a link can be revoked and made again ([ADR-0357](./adr/0357-an-invitation-link-is-not-a-key-so-the-console-shows-it-with-copy-first-and-no-acknowledgement-and-keeps-the-last-one-on-the-page.md)). A person is listed by name; their identifier is on their own page and the search still matches it. Where it is not denied, Pending invitations lists those that can still be accepted, by role, who sent each, and when it was sent and expires, each cancelled from a confirmation; garam never shows a link again, so the add member page holds the one it made in memory until the page is left (ADR-0487), none pending shows no such part, and a read refused or unanswered is said ([ADR-0136](./adr/0136-a-pending-invitation-is-listed-by-an-id-that-admits-no-one-and-revoking-deletes-it.md)). A person's page names their role and since when. It offers, per what the server does not deny, a change to another role, removing the member, handing the caller's ownership over, and, on the caller's own page, leaving; each is confirmed in a dialog ([ADR-0241](./adr/0241-an-organization-changes-its-members-by-role-change-removal-leave-and-ownership-transfer-and-always-keeps-an-owner.md)). A list the caller is refused is said, never shown as empty                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| Registered bots  | **On the design system.** The personal bots members registered with the organization under `…/registered-bots` ([ADR-0251](./adr/0251-a-registered-personal-bot-is-a-soul-its-owner-hands-an-organization-by-a-handshake-and-nothing-else-of-it-crosses.md) is the handshake, read from `listBotRegistrations`): active ones in one list and applications in another, each row with its owner, its state, its isolation and an isolation change since it was accepted; the bot runs on its owner's PC, which the console says in its own words. A registration's page shows its SOUL, which only its owner and an administrator read (another member is answered 404), and, where the server does not deny `iam:bot.register`, accepts the SOUL version shown (a SOUL revised since is refused by the server), refuses an open application, or ends an active registration, each from a dialog naming the act, and gives its owner the end of an active registration, which tells them the bot and its memory stay with them ([ADR-0309](./adr/0309-a-registered-bot-is-a-principal-of-its-organization-that-takes-roles-through-groups-and-projects-leads-as-a-person-does-and-is-shown-with-its-owner.md)); The page is in Korean or English by the language the person chose in the app settings menu, else the browser's, which its first choice, Browser language, returns to by forgetting the choice, else English ([ADR-0256](./adr/0256-platform-web-takes-its-language-from-one-cookie-then-the-browser-and-words-its-screens-from-one-catalogue.md)); the shared components (data tables, copy and secret controls, action dialogs, the not-found and unreachable notices) and the control service's refusal sentences word themselves from the same catalogue, a client component reading the language from the root layout's `LocaleProvider`; the other pages are in English alone until #2793 moves them. An organization asks no member for a bot (garam ADR-0335). A list the caller is refused or the server did not answer is said, never shown as empty. An active registration's page says where each role the bot holds comes from, and marks a team's role held back while its owner is not in that team, and a project's while its owner is not in that project (ADR-0363)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| Overview         | **Admin's first list** ([ADR-0271](./adr/0271-admin-holds-an-overview-members-bots-and-requests-and-people-is-a-directory-of-the-organizations-people-and-bots.md)). Four figures, People, Bots, Requests and Products (linked to Products), or, for an organization of one member with no bot, three first steps (invite, register a cluster, make a bot) in their place, and Needs you: each bot registration awaiting review and each invitation no one accepted, with the page that settles it. A figure whose read was refused or not answered shows as unknown and says so, never zero; a caller refused every read, and one who is not an owner or an administrator, is told the page cannot be viewed. Recent shows the newest five of the audit's records and the organization's events, by time, naming a subject by its identifier and leaving an app installation's refusals to the log, with a link to the log; the header's "Mail everyone" opens a dialog with a subject and a message and says how many members it reached, and a read or send the server refused is said, never shown as an empty list ([ADR-0282](./adr/0282-an-organization-lists-what-happened-in-it-beyond-the-audit-an-administrator-mails-every-member-and-reads-every-registered-bots-access-log-in-one-call.md))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| People           | **A directory.** The organization's people and bots in one list, filtered to people or bots by the address, each linked to their page with a dot, on a person, for whether they are online, offline when not reported, and no dot on a bot, which cannot report ([ADR-0278](./adr/0278-an-organization-shows-whether-its-members-and-bots-are-online-and-what-each-was-given-to-do.md)). An active registered bot is listed among the bots with its owner beside it and links to Registered bots, since its own page answers only its owner and an administrator ([ADR-0309](./adr/0309-a-registered-bot-is-a-principal-of-its-organization-that-takes-roles-through-groups-and-projects-leads-as-a-person-does-and-is-shown-with-its-owner.md)). The caller's own dot reads online. A person's page shows the dot and Working on: what they were given, the open items first, a form to give work where `iam:work.give` is not denied, and the states an item can move to where the caller may move it. The sidebar shows the caller's own dot and reports them online while the organization is open. Where `iam:org.invite` is not denied it links to Members ([ADR-0271](./adr/0271-admin-holds-an-overview-members-bots-and-requests-and-people-is-a-directory-of-the-organizations-people-and-bots.md)) The bots declared on the organization's clusters are listed with them, and a registered or cluster bot opens its profile on Bots ([ADR-0365](./adr/0365-the-console-opens-a-bots-profile-from-bots-and-from-the-chat-header-and-bots-lists-every-bot-with-where-it-runs-while-start-and-pause-wait-for-the-place.md)).. A person's page has an Access tab saying where each role they hold comes from, the membership, a group or a project, with a link to the group or project, read from `getMemberAccess` (ADR-0363)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| Members          | **On Roster.** Under `…/members`, in Admin. A caller who is not an owner or an administrator is refused on the server ([ADR-0271](./adr/0271-admin-holds-an-overview-members-bots-and-requests-and-people-is-a-directory-of-the-organizations-people-and-bots.md)). The organization's people, apart from its bots ([ADR-0116](./adr/0116-people-and-agents-are-listed-apart-under-organization-and-a-page-explains-only-what-is-not-self-evident.md)), and the organization's active registered bots in the same table, a bot marked by a square mark and a Bot tag, each person with their role as a select in the row where the caller may change it; the chips All, People, Bots and Invited, and the team and role filters, are kept in the address. A role change is sent at once and its toast offers Undo; Remove from organization, in a person's row menu, is sent once its Undo has been seen for ten seconds. The chosen people, offered once rows are selected, or one row's, are added to a team, one request each since garam takes one member per request, offered only for the teams the server does not deny, asked in one check. Inviting a person ([ADR-0006](./adr/0006-invitation-tokens.md)) is the header's one action, kept there inactive with the reason where the server denies it; its dialog invites as Member unless another role is chosen, opens on arrival at `…/members?invite`, and shows the link it made with Copy first and no acknowledgement, Copy closing it, since a link can be revoked and made again ([ADR-0357](./adr/0357-an-invitation-link-is-not-a-key-so-the-console-shows-it-with-copy-first-and-no-acknowledgement-and-keeps-the-last-one-on-the-page.md)). A person is listed by name; their identifier is on their own page and the search still matches it. Where it is not denied, Pending invitations lists those that can still be accepted, by role, who sent each, and when it was sent and expires, each cancelled once a toast that offers Undo has been seen for ten seconds; garam never shows a link again, so the add member page holds the one it made in memory until the page is left, none pending shows no such part, and a read refused or unanswered is said ([ADR-0136](./adr/0136-a-pending-invitation-is-listed-by-an-id-that-admits-no-one-and-revoking-deletes-it.md)). A person's page names their role and since when. It offers, per what the server does not deny, a change to another role, removing the member, handing the caller's ownership over, and, on the caller's own page, leaving; a role change and removal offer Undo from a toast, handing ownership over is confirmed in a dialog, and Leave is off for the only owner, with the reason beside it ([ADR-0241](./adr/0241-an-organization-changes-its-members-by-role-change-removal-leave-and-ownership-transfer-and-always-keeps-an-owner.md)). A list the caller is refused is said, never shown as empty                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| Bots             | **On Roster.** The organization's bots, apart from its people (ADR-0116), each shown by the name the organization gave it or by its identifier where it has none ([ADR-0119](./adr/0119-a-managed-agent-carries-a-display-name-on-its-own-record-set-at-creation-and-renamed-on-agent-rename.md)), failing ones first, each reading as one state derived from its two reports, in [ui-words.md](./ui-words.md) §Bot state's words, with the sentence its page gives under it, no identifier beside a name, filtered by team and, where the bots run in more than one place, by what runs it, read from the assignment's assignee, kept in the address, and added to a team as People's are. A bot declared on one of the organization's clusters (`listChatBots`, ADR-0303) is listed with them, in the state garam's judgement gives it and the declared-bot words of its place's page, or as not set up where its cluster refused the setup now declared, or as "Setup applied" where the cluster applied it and no report says more, and so is each active bot a member registered from their PC, in the presence its PC reports, with its owner. Each row tags where the bot runs, "Owner's PC" or "Org cluster" with the cluster's name, and its name is a button, the row's one tab stop, that opens the bot's profile beside the table; the panel takes focus, Escape closes it and returns focus to the name, its Chat button leads to the conversation, its Settings button to a bot's page where it has one, and the `bot` address opens one as the page loads, the panel being a column from `xl` and fixed over the page below it, 400 pixels wide until its edge is dragged, and a row below `sm` keeping its state and place under its name ([ADR-0369](./adr/0369-the-bots-profile-is-the-desktops-panel-a-bots-row-stays-readable-at-390-pixels-a-chat-message-is-drawn-as-markdown-and-a-source-that-answers-5xx-is-said-not-fatal.md); [ADR-0365](./adr/0365-the-console-opens-a-bots-profile-from-bots-and-from-the-chat-header-and-bots-lists-every-bot-with-where-it-runs-while-start-and-pause-wait-for-the-place.md)). Selecting rows acts on those the search shows, drops a row that left the list and leaves select-all indeterminate while only some are chosen, and a list read that failed is said above the table. The chosen rows are stopped or started again too (`stopBotWorkspace`, `startBotWorkspace`, garam#4104), each on a dialog that says what follows: it is asked of the chosen bots of a cluster alone and names the others with the reason, and a bot garam refused stays in the dialog with its name and the reason, to ask again of it alone. Both stay inactive with the reason where no chosen bot is on a cluster or `iam:bot.place` is denied on them. Creating one is the header's one action, or the empty state's alone where there is no bot, which then shows no filter or search, kept inactive with the reason where the server denies it. A bot's page, for every bot the bots list holds, is headed by its face, its name or identifier, and under the name that same one state with where the bot runs, linked to the cluster where the caller can list it; beside them "Message", absent where `iam:chat.post` is denied, leads to the conversation. Only where the bot is not well does a card above the tabs say why, with the two states its operator and the bot itself report folded under "Status details" ([ADR-0053](./adr/0053-an-agent-and-its-operator-report-state-on-the-machine-listener.md)) and when it last reported. Its Overview holds one row each for what the bot does and its engine and model where it has a declaration, its model usage, and the generation garam last activated where the bot read answers one and nothing where it does not (#1576); what holds it, a cluster or a PC ([ADR-0082](./adr/0082-a-standalone-host-runs-its-agent-under-a-supervisor-an-administrator-approves-by-its-keys.md)), is said by the header and by the Overview's first line. The header's menu offers "Rename…", inactive with the reason where the server denies it. Above it, for a bot declared on a cluster, stands "Stop…", or "Start again…" where someone stopped the bot or its place stopped it for its disk or its egress: what the declaration asks for decides, since the place's report follows it, and both are inactive with the reason where `iam:bot.place` is denied. A bot declared on one of the organization's clusters has a "Settings" tab, absent where `iam:bot.place` on that instance is denied: it shows the declared engine, its sign-in, model route and model, picked as on New bot and saying where the declared model may no longer be used, and, folded, the CPU, memory and storage of its workspace's own template, an empty one taking the cluster's default (New bot asks none), and saving writes the next generation of the declaration with every other member as garam holds it, adding the `hub` tool it takes to be given the task tools where it lacks it ([garam ADR-0383](https://github.com/garamsh/garam/blob/c0cf8e32b423d91441392f7903daeb9f3f236473/docs/architecture/adr/0383-a-bot-declared-on-a-cluster-works-tasks-through-its-places-connector-which-holds-its-garam-token-and-gives-the-workspace-a-tool-token.md)), or nothing where the generation moved since the tab was read. A declared bot that no report has named yet has the same page from the chat bots list (`listChatBots`), without the parts only a bot record answers: no Execution tab, generation, "Rename…" or "Your access". Its Status card says where its cluster has no model route for its engine, and holds what the cluster said of a refused setup, folded away. Its row menu and profile lead to the settings tab, which reads its declaration from the cluster it is declared on and says where that read was refused or not answered. A bot only reported has no Settings in its row menu. Moving a bot to another PC is not offered: a member hosts it from their PC ([ADR-0328](./adr/0328-garam-ships-no-standalone-host-and-a-pc-hosts-a-bot-only-through-a-members-enrollment.md)). garam keeps no PC supervisor to stop (garam ADR-0337), so the menu offers no "Stop running on <host>…". New bot is the one button that makes a bot, and its page asks only what the organization's setup leaves open ([ADR-0354](./adr/0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)): where a cluster of it hosts bots, the bot is declared there with that `hub` tool, its engine and model, and its namespace, one folded row each that says the value it holds, and Cancel beside the button that makes it. It starts on the first cluster that has connected, always names the cluster the bot runs on, a picker where there are several and saying where one never connected; the namespace comes filled from the cluster's report, its row open to type one where none was reported; the model is picked from the models its route allows, by name, searched and grouped by maker, with one already chosen, a route that does not work listing its models dimmed with the reason, and the route asked only where the cluster has several for the engine; a subscription picks from the models garam knows for the engine, or leaves it to the engine; where no model can be used, a person who registers clusters is given the guide to add one and anyone else is told to ask them; and picking another cluster starts every value of the cluster over; else, where it registered an operator, it is created from a template the control service published; else the page recommends making it on the person's PC, the app's download first and Register a cluster beside it. No form there sends garam a definition or a value ([ADR-0090](./adr/0090-garam-accepts-no-new-agent-definition-and-keeps-the-ones-it-holds.md)); below the wizard, Templates lists the control service's published templates and profiles and publishes a template version, shown only where a hosted operator's grant reads them. A bot's Overview says its operator's control service created it or the PC it joined from; its name is renamed or cleared from the menu, which keeps the item with the reason where the server denies `iam:bot.rename` on that bot; a refused bots list is said rather than shown as none. The hosted operator's control service is reached for its published templates and profiles, publishing a template version, creating a bot from one, and a bot's pending, rendered and runtime-reported execution (§How it reaches a control service). garam's retired templates are not shown (ADR-0116) |
| Projects         | **On the design system.** Lists the projects the organization owns, each with its identifier, and creates one from a dialog the list's header opens, which is also its empty state's next step — a bot's GRN names the project it was minted in ([ADR-0001](./adr/0001-grn-segments.md)), so an organization holding none cannot reach that path from the console. A project's page reads its members by name, adds and removes people and bots, renames it and deletes it once its name is typed, on the same membership parts a team's page uses (`platform-web/src/app/console/_components/membership/`), registered bots with their owner among them, with Your access. A list the caller is refused is said, never shown as empty                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| Connectors       | **On Roster.** One screen in three groups, each read under its own permissions, so a group the caller is refused is said and the other still shown ([ADR-0387](./adr/0387-clusters-apps-and-connections-are-one-connectors-screen-in-two-groups.md)). Services holds the organization's connections to outside services (ADR-0342 in garam), each with whether its grant still renews and which bots may use it; a provider whose own page asks for every permission it has, or takes a choice that holds for everyone there, is said so before a person is sent to it. It also holds the connectors it may install, save the connector program, all in one list whose rows each show one state or offer one action. Bot clusters is where the organization's bots run, one list and nothing else ([ADR-0405](./adr/0405-the-connectors-screen-is-a-list-of-clusters-and-no-fold-collects-what-has-no-place.md)): a row per cluster, and per instance of another connector granted bot hosting, each the name, one state, the number of bots it runs, which opens Bots narrowed to it, and a menu with Update, the upgrade guide, and Disconnect. A broken model path the connected cluster reports is that row's state. Blocking every cluster's bots and removing every cluster's connection are in the list's own menu, each offered unless the server denies it. The connector program's addresses lead here. A source refused or unanswered is said, and the page then shows no count. Where no cluster is registered and every source answered, a banner says so in one line and no empty list is shown under it. Register a cluster is the group's action ([ADR-0354](./adr/0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)): it asks a name alone and creates the connector's instance, which shows the token its chart installs with, or, where the connector program is not installed, installs it first. The Operator registration dialog, which asks the two identifiers, opens only from `?connect`. No PC is listed: garam keeps no standalone host's supervisor ([garam ADR-0337](https://github.com/garamsh/garam/blob/b9a55c6f1d3ab081791d172080846bc3b905989e/docs/architecture/adr/0337-garam-keeps-no-standalone-hosts-supervisor-and-its-approvals-and-routes-go-with-no-alias.md)), and the page offers no approval, cancel or revoke. A list the caller is refused is said, never shown as empty. Mail domains holds the domains the organization's bots have mail at ([ADR-0476](./adr/0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)), each with one state, and connecting one asks its name alone. A domain's page lists the records to write where its DNS is managed and what was found of each, checks them on a press, and removes the domain once the person was told whose addresses stop. The group is left out where the server has no mail service, which the server says.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| Clusters         | **On the design system.** A cluster row is an operator the organization registered ([ADR-0045](./adr/0045-an-organization-registers-an-operator.md)), one row per Operator: its cluster manager and the control service whose record names it, or "Not connected", and a control service whose cluster manager garam no longer holds listed by its own name as having its cluster manager not registered, paired by that record alone ([ADR-0124](./adr/0124-an-operator-is-registered-as-a-pair-in-one-step-and-its-control-service-names-its-manager.md)). The row is listed by its cluster manager's name over how many bots it runs, with the cluster's last contact (#1047), or "Not checked" where a read that failed may hold one; the control service's record is reached from the cluster page's Control service tab. Every hosted operator whose grant carries `iam:operator.read` is asked, each through the operation-authority seam under its own authority, and the answers are merged by GRN, since a service answers only for the controllers that reached it: an operator a service that answered lists among its grant's controllers but left out, or one that reported no image, is not reported; one no answering service serves is not checked, with the reason in the console's words where a service refused or did not answer; a control service's own identity that names no manager is called a control service rather than a cluster; none is shown as an empty list; no service is asked where every operator is a control service, an organization with none hosted shows no notice, and no contact is shown where the server denies the caller `iam:operator.read`; connects one by registering its cluster manager and control service together in a dialog over the list, or the control service of a cluster manager no control service names yet, which that cluster manager's setup page preselects, offered unless the server denies the caller registering, which opens the setup page, since registering issues nothing ([ADR-0117](./adr/0117-garam-keeps-no-legacy-path-no-live-deployment-uses.md)); that page issues a pair's two keys in one step, each shown once and saved as its own file, gives each the Secret it reads it from, and waits for both first sign-ins, resuming from the keys garam holds by issuing only the one missing; a single identity's page issues, rotates and replaces its one key ([ADR-0102](./adr/0102-an-operator-proves-its-identity-by-private-key-jwt-and-agents-share-enrollment.md)). An operator's page has Overview, Keys, Control service, Delegation and Settings: what garam knows of it, and the same report in full: each image's name and reference, its digest where one was given, shortened and copied whole, when they were reported, and its last contact; its keys, rotated from its setup page and revoked after a confirmation saying what disconnects; its control endpoint; its delegation; and its name and description. A danger zone deletes it once its identifier is typed, saying that work already running in its cluster does not stop ([ADR-0074](./adr/0074-an-operator-carries-a-name-and-description-and-the-console-gives-it-a-page-of-its-own.md))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| Permissions      | **On the design system.** The organization's role links, guardrails and permits, read through garam's relay to the policy service, which holds and decides them ([ADR-0169](./adr/0169-the-platform-relays-an-organizations-role-links-guardrails-and-permits-to-the-policy-service.md)). The list shows each policy's name, kind, state and default version, its identifier left to the policy's page, and opens a page per policy; a Create policy action opens a form for a guardrail or a permit, offered unless the server denies every kind (below); a role is given to a team on the team's page instead (ADR-0363). The new-policy and new-version pages save from their header, and offer to try the text before it is saved, which stores no policy and is recorded as a trial ([ADR-0430](./adr/0430-the-policy-service-tries-an-unstored-policy-with-its-own-decision-path-and-records-the-trial-apart-from-denials.md)). A trial there, and on the Test permissions tab, asks up to twenty permissions on one resource in one call ([ADR-0456](./adr/0456-the-policy-service-renames-and-stops-a-stored-policy-and-answers-several-actions-at-once.md)). To a caller who may read policies it names the policies each decision rests on as the list names them, one of the system's as made by itself, never by a name the platform stored. A policy's page shows the default version read-only, as Cedar text for a guardrail and a permit and as its role, scope, principal and resource for a role link, and lists every version, any of which can be compared with the default. A draft is activated, any other stored version is made the default, a rollback where it is older, and a policy is deleted once its name is typed. Each of these writes is offered unless the server denies it to the caller, by the action the platform checks that kind's write or removal by, asked on the organization and not on the policy (`iam:permit.write` for a permit's writes, `iam:policy.delete` for its removal) ([ADR-0103](./adr/0103-the-console-has-one-design-system-and-asks-the-server-what-a-caller-may-do.md)), and the service refuses it again where it should; a refusal, a service that cannot decide and one that does not answer in time are each said in the dialog that asked, never as a success. A list or page the caller is refused is shown as refused, never as empty. Neither page explains a decision; Your access does, from the policy service's reasons ([ADR-0174](./adr/0174-the-explanation-comes-from-the-policy-service-the-old-policy-endpoints-go-and-the-parity-matrix-is-retired.md)). The console writes a guardrail or a permit in a Cedar text editor, and a new version of a guardrail or a permit in the same editor, each offered unless the server denies it, asked on the organization for a new policy (`iam:policy.create`, `iam:permit.write`) and for a version (`iam:policy.update`, or `iam:permit.write`). A new version is stored and not the default, and the page says so; moving the default stays the control above. A role link written before stays listed, read and deleted here, and the editor's refusal is the service's message at the editor ([ADR-0173](./adr/0173-the-console-writes-role-links-guardrails-and-permits-through-the-relay.md)). A rule's page shows when each version was written and, to a caller who may read the audit record, what was done to the rule, read from that record kept to the one policy                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| Access log       | **On the design system.** One list of what was done in the organization, answered by `listAccessLog` ([audit.md](./audit.md)): when, who and whose bot, the event in words, the item and the result, newest first, with older lines read on asking and no order by column. It is narrowed by person or bot, kind of event, result, period and a name, each kept in the address, and it hides what nobody of the organization caused until asked. No identifier or action name is shown, and an event or a kind the console does not know reads by a general name. Under 768 px a line is a block. A call of a connection says under its item the service's name of the tool, who allowed it and how it ended, a state the console does not know left out. It offers no undo yet, though the server serves one (`undoOrgChange`). The section is offered unless the server denies `iam:audit.read`; a refused read is shown as refused, never as empty, and a server that does not answer as unreachable                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| Settings         | **On the design system.** General, the organization's name renamed in place, and its identifier to copy (the rename's Save is off until the name differs; [ADR-0405](./adr/0405-the-connectors-screen-is-a-list-of-clusters-and-no-fold-collects-what-has-no-place.md)); where the server has the setting, where the bots on its clusters may go, any public address or the listed hosts alone, offered to who may rename, saved by a press that first says how many bots it holds to the list; for an owner, the way to "Company data" (`…/settings/data`), which prepares and downloads what the company made as one file, sends the person to sign in again before each where they last did over ten minutes ago, goes on with the press after it, and lists by kind what could not be put in; nothing of it is shown where the server keeps no files or to anybody else; for an owner too, the way to "Garam staff access" (`…/settings/staff`): what garam's staff may read, chosen as teams and projects, and tasks by title or by a pasted link, with a reason and an end of 1, 3 or 7 days, none of which is chosen beforehand; allowing and changing send the person to sign in again as above, after which the window shows what they chose and waits for another press; ending asks for no sign-in; and the list of what staff read, which stays after the end; nothing of it, and no sentence about garam's staff, is shown where the server answers 404 to the grants or to anybody else; and a danger zone that deletes the organization once garam has counted what the deletion takes, read again when the dialog opens, and the person has typed the organization's name ([ADR-0065](./adr/0065-garam-states-what-deleting-an-organization-destroys-before-the-act.md)). The count names each kind the organization holds; where garam did not answer the count, the dialog says so and has no confirm field, so the delete cannot be confirmed. Each write is offered unless the server denies it to the caller, and a caller denied the rename reads the name instead, with no sentence saying so.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |

The Store is reached from the sidebar's foot (ADR-0355), for the
person and not for an organization
([ADR-0272](./adr/0272-the-desktop-and-the-console-show-the-store-as-a-shop-window-a-product-an-order-and-my-orders-and-an-organizations-products-read-from-the-platform.md)):
`/console/store` is the shop window, `…/store/products/{product}` a
product with its order form, `…/store/orders` the person's orders and
`…/store/orders/{order}` one with its steps, conversation and result. A
cover is served through `…/store/cover/{product}`, which carries the
session. The shop window filters by kind and a card says how long the
product usually takes; a product's page shows how it is made (its chain of
processes), the maker's counts, and an order form that attaches documents;
an order shows "Your turn" when it waits for the person, the documents they
attached and the files the maker handed over, each read through
`…/store/orders/{order}/files/{file}`. The maker's order page reads and
hands over files through `…/products/{product}/orders/{order}/files`
([ADR-0275](./adr/0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md)).

Every section's empty state is one line, and the page's create action
where it has one, the header's repeated (ADR-0116), centred in the pane
under the section's icon drawn large and soft, with no box around it
([ADR-0358](./adr/0358-the-console-follows-the-desktop-a-dialog-opens-on-its-first-field-and-asks-before-dropping-writing-a-screen-stays-across-a-menu-click-and-an-organization-opens-on-today.md)). What an empty state
can carry is `platform-web/src/app/console/_components/empty-state.tsx`,
which is authoritative for it.

A connection to an outside service is given to a bot on that bot's
page, a cluster bot's under its settings and an active registered bot's
below its place
([ADR-0477](./adr/0477-garam-server-calls-an-organizations-connected-services-itself-one-function-decides-each-call-and-a-call-that-waits-is-a-row-handed-over-once.md),
garam ADR-0483;
`platform-web/src/app/console/_components/bot-connectors/`). The list
says each connection's value, allow or ask, why it cannot be used, and
who the bot's questions go to, and draws no control the server would
refuse the caller. A value it does not know is drawn as ask, and a
service that asks to be named where its content is shown is not offered.
A server that answers 404 draws no such section. Connecting a service
opens its site in a new tab: the Connectors screen that tab comes back
to tells the screen that waits, over a broadcast channel of the
console's origin, how it ended.

A bot's mail is under its connectors on the same two pages
([ADR-0476](./adr/0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md),
garam ADR-0482;
`platform-web/src/app/console/_components/bot-mail/`): whether it has
any, its address, whether a send asks first, and who reads it beside the
person its questions go to. One save sends all of it with the version it
was first read at, so a change another person made in between is refused
and said, and is not written over. Who may not set it reads it, and a
member with no part in it sees it only while it is on. It is not drawn
where garam has no mail service. Under the mail domains in Connectors, an
administrator chooses who is responsible for mail whose person left.

`/console/orgs/{org}/members`, the one list People and Bots were
until ADR-0116, and a person's page under it redirect to People, and
`…/operators`, everything under it, and `…/hosts` redirect to
Connectors' bot clusters
([ADR-0204](./adr/0204-the-console-menu-is-home-projects-bots-and-people-and-teams-and-the-rest-sits-in-organization-settings.md);
`platform-web/next.config.ts`); no other former address is kept
(#1592); `…/places` and `…/clusters` redirect to
`…/connectors#bot-clusters`,
`…/apps` to `…/connectors#services`, `…/connections` to `…/connectors`,
and what is under each of them to the same place under
`…/connectors/clusters` or `…/connectors/services`, with its query
(ADR-0387).

Organizations are created, and an invitation is accepted at
`/console/invitations/{token}` — which is itself behind sign-in,
because accepting one joins an existing account to an organization.
The page reads the invitation first (`GET /v1/invitations/{token}`, which
needs no session) and names the organization and role it admits to;
one already used, expired or unknown is said, with nothing to accept.
Accepting lands in that organization. A visitor without a session is
sent through the console's `/auth/sign-in` to the site, whose `/login`
takes the path as its `next` parameter, which
`/login` and `/register` carry between them and return to once a
session exists, so the token survives either way in
(`platform-web/src/lib/return-path.ts`, which returns only to a console
path, on the console's origin). The session reaches the console from
the site by a one-time code the console redeems on its own host
(`platform-web/src/app/auth/`, [sign-in.md](./sign-in.md)). A session
the backend rejects behind a cookie the browser still holds is sent the
same way:
`platform-web/src/proxy.ts` stamps each console request with its path,
and the redirect reads it back. Each provider button, Google's and
Apple's, posts the same path in its form body to
`POST /v1/auth/login/{provider}`,
which holds it with the login's state, so the provider round trip lands
on it too.

A CLI is signed in at `/console/device`, behind sign-in for the same
reason, so the proxy and the return path above bring a signed-out
visitor back to it with its code. The page shows the code,
prefilled from the address, and one line naming whom approving signs
the CLI in as. Approve, its one primary action, or Deny sends
`POST /v1/auth/device/approval` on the person's session (ADR-0120), and
a code garam holds nothing pending for is said beside it. No read
answers a pending code's client name, so the page names none.
`/console/settings/profile`, reached from the user menu, lists the
person's browser and CLI sessions (`GET /v1/me/sessions`) with when each
signed in and expires, marks the one the page was opened on, and revokes
any after a confirmation (`DELETE /v1/me/sessions/{session}`). Revoking
the current one signs that browser out. garam records no last use, so
none is shown.

`/console/account` is the account screen that stays when the web's
screens for members go
([garam ADR-0476](https://github.com/garamsh/garam/blob/14262b7b13e8b6a7aab2d59ebd480da72b5fe7a0/docs/architecture/adr/0476-the-web-keeps-the-console-alone-of-its-screens-for-work-and-an-organization-is-managed-there-alone.md)):
the ways to sign in, the password and deleting the account. The app
opens `/console/sessions`, which leads there with its query. `?account=`
is the app's user GRN: where the browser is signed in as another user,
the screen says so, names the account it is signed in as, holds every
change and offers signing in again, which comes back with the value. A
value that is not a user's GRN is as none, and no value decides what a
person may do.

A change is made to no other account than the one its screen was drawn
for, since another tab may sign the browser in to another. The deletion
and the password forms post that account, and nothing is done where the
session is another's or cannot be read. The links to `/sign-in-methods`
name it as `shown`, where that page stops at saying whose the browser
is; `account` rides along for the way back to `/console/account`. What
the screen could not read it says where it would stand. `/console/in-app` says a removed screen's work is done in
the app and links the download; no address leads to it yet.

`/console/slack-link` is where a member links their own Slack account
([ADR-0478](./adr/0478-garams-slack-app-commits-a-signed-event-before-it-answers-links-a-member-by-slacks-own-sign-in-posts-through-the-one-function-of-calls-and-deletes-what-it-read.md)
decision 5). The app opens it with `?org=` and `?account=`, which is
compared as the account screen does it, and the button opens Slack's own
sign-in. garam sends the browser back with `?result=`, which words why an
account was not linked; whether one is linked is read from garam and
never from the address.

Both screens end with deleting the account (garam ADR-0420): its
button signs the person in again, `/auth/sign-in?again=1`, which asks
the issuer for `prompt=login`, and the dialog opens on the page they
come back to. It says what happens to what, or names the organizations
the person alone owns, with the way to hand over or delete each. Once
asked for, the console answers every page with the site's `/login`,
which says the day the account is erased, or the organizations that hold
it up past that day, and keeps the account or signs out. Where the
console names people itself, one who left is "Former member", with no
identifier in the name's place
(`platform-web/src/features/orgs/person-name.ts`); the pages of Cowork
take their names from `@garam/design`.

The code is not a token: approving a code someone else
started signs their CLI in as the approver, so the page says whom, and
it sends no referrer, since the code can ride in its address.

Where the token may appear is fixed:

- **In the invitation link and the sign-in's own URLs only:** the
  site's `/login` and `/register` with `next=…` or `continue=…`, the
  console's `/auth/sign-in?next=…`, and the issuer's authorization
  request, which carries it as `next` (garam ADR-0340).
  Every one is served or redirected to with `referrer: no-referrer`,
  and a link carrying one does not prefetch. The invitation link is
  the console's and the sign-in the site's, so a redirect between them
  crosses origins (ADR-0131 §Consequences).
- **Nowhere else:** in no redirect to an origin garam does not serve,
  in no client storage, and in no other URL.

No organization, group, project or user is addressed by its GRN
anywhere in the interface. A policy's Cedar text and a role link's
principal and resource name things by GRN, and the console shows them
as written, which is content rather than addressing
([ADR-0169](./adr/0169-the-platform-relays-an-organizations-role-links-guardrails-and-permits-to-the-policy-service.md)). The console shows names and addresses
resources by the identifier segment the API's own paths take
([ADR-0011](./adr/0011-console-shell.md),
[ADR-0001](./adr/0001-grn-segments.md)).

## How it reaches garam

**One module.** `platform-web/src/lib/garam.ts` holds the only call to
the backend anywhere under `platform-web/src/`, and
`site-web/src/lib/garam.ts` under `site-web/src/`, each a configuration
of `lib/platform-sdk-ts/`'s one client; every read and every Server
Action goes through it. That is what makes the boundary checkable rather
than asserted: one file to read to know everything the application asks
for.

**It words what it refuses.** A Server Action garam refused returns
the sentence `platform-web/src/lib/refusal-copy.ts` writes for the
answer's `reason` where garam sent one it documents, naming the place
its `path` points at. Otherwise the sentence is the one for the HTTP
status and `kind`, read for the operation that asked where the pair
means something particular to it. It is never one matched from the
English of `message`. That text reaches a person only quoted inside
the generic sentence for a refusal nothing maps.

**It checks what it hands back.** Every read gives the seam a parser
for what garam's `api/openapi.yaml` says the operation carries, so a
body that does not match is refused there rather than reaching a page as
a field nothing proved. A parser may demand no key that operation does
not carry either, so no field garam's `api/openapi.yaml` does not
describe can be what the console refuses a body for. A value it can: a
GRN field the console cannot read is refused here rather than thrown at
whichever page reached it first. That refusal is a third answer beside
the two the seam already has: a refusal is the backend deciding, an
outage is the backend not answering, and this is the backend answering
outside its own specification. Nothing downstream checks a field again.

It is reached over two paths, and only one of them is the rewrite:

- **The browser** reaches the backend under `/api/*` on this origin, so
  the `garam_session` cookie stays same-origin and no CORS layer is
  needed (ADR-0009). This is the path the OAuth round trip and the
  provider sign-in link take.
- **A server-side render** calls the configured address directly,
  because it is not a browser and has no origin to keep. The rewrite
  exists for the browser, not because it is how the application reads
  data.

Both read that address when the process starts, from `GARAM_API_URL`,
so a published image holds none and a deployment sets it. The browser's
path is a rewrite in each app's `src/proxy.ts`, not one in
`next.config.ts`: a config rewrite is evaluated when `next build` runs
and written into the standalone server, which is how an image used to
reach only the api Service a release named `garam` renders
([ADR-0056](./adr/0056-a-published-web-image-is-bound-to-the-release-name-garam-and-make-ci-checks-the-binding.md),
superseded by [ADR-0150](./adr/0150-a-web-image-reads-the-api-address-when-it-starts-and-a-published-image-is-bound-to-no-release-name.md)). The proxy drops the `/api` segment and
sends the rest, query included, to the address, and streams the response
back. With no address the production schema fails to parse and every
request, the probes included, answers 500, so a pod without one is held
out of service by its readiness probe.
`make web-image-e2e` and `make site-image-e2e` run one image against two
backends, and search the image for an address.
`deploy/charts/garam/README.md` §Choosing a release name is
authoritative for what a deployment sets.

The address is server-side only and never reaches a browser. It is
declared once, as a typed schema in `platform-web/src/env.ts`, parsed at
import, which happens when the first request arrives and not when the
process starts. The process stays up, and with no `GARAM_API_URL` every
route answers 500, the probes included (ADR-0150;
`platform-web/e2e-image/web.spec.ts` runs an image with none and expects a 5xx
from `/api/healthz` and 500 from `/readyz`). That file is also the
authority
`make -C deploy/charts ci` reads the application's environment names
from
([ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)),
so adding a variable here is a change the chart has to answer for.

**A page asks what it offers.**
`platform-web/src/lib/permission-check.ts` puts the actions a page
offers to `checkPermissions` in one request through the seam above, and
answers each one allowed, denied or unknown
([api-surface.md](./api-surface.md) §What decides the rest). Unknown is
an action the server answers it cannot decide, or a check that could not
be asked or answered outside its contract; the last is logged on the
server. What a page does with each answer is §What it does not decide.

Sign-in state is read from the backend's `/v1/me` and never inferred from
the cookie (ADR-0009).

## How it reaches a control service

**Its peer is the merged Operator wire.** The console's create, read
and publish calls are the control routes at garam-agent-operator `dev`
`8e11169334086f00225654de1a57d5f16006412f`: create (#244,
`5e4680077f03c4a1c39ae0d1d65e1ffb203c9577`) and the template, profile
and execution reads, template publication and CORS answer (#277,
`5ef745aabdd152b988ef04b50d283fd094183380`). garam#1217 records a run
against them. The operators' reports are `GET /v1/orgs/{org}/operators`
at garam-agent-operator
`ba691a69ad0612ff5653d2facce5668ea12cbec9` (#364). The console's calls
are tested against a stub of that wire, with garam real:
`platform-web/e2e/control-service.spec.ts` for the bot and template
calls, and `platform-web/e2e/operators.spec.ts` for the reports. A
recovery control is not built ([operators.md](./operators.md) §Delegated
operation authority).

**One module, in the browser.**
`platform-web/src/lib/operation-authority.ts` holds the only call to a
control service. The browser makes it, because the control service's
CORS answer is what admits the console's origin; the console's own
server never calls one.

- **One authority per call.** A Server Action mints it through
  `platform-web/src/lib/garam.ts` like any other write, and the browser
  holds it only for that call: never in storage, a URL or a log line. It
  is sent as `Authorization: Garam-Operation`, with no cookie, and a
  redirect is an error rather than followed.
- **The URL is built once.** It is the registered endpoint and the
  route, and its `pathname + search` is the request target the
  authority binds; the same object is what is sent, so nothing
  normalizes one and not the other.
- **Only the registered endpoint.** The console calls the endpoint an
  administrator registered on the operator's page and no other
  address. An operator with none is not reached.
- **The model carries its embedding.** A template version names the
  model's embeddings endpoint beside the model, absent where it names
  none, and publishing from a version on screen sends it unchanged.
  Which models need one is the control service's to decide and refuse
  (garam-agent-operator ADR 0052 and ADR 0053 at
  `8e11169334086f00225654de1a57d5f16006412f`); the console shows the
  refusal.
- **It words what it refuses.** A refusal reads the sentence
  `platform-web/src/lib/control-refusal-copy.ts` writes for the `kind`
  the control service named, or for the HTTP status where it named none,
  read for the operation that asked where that means something
  particular to it. A kind that file does not list, and a status it
  does not map, read one fixed sentence saying what to try. The control
  service's `message` is never shown. The kinds listed are the ones the
  Operator documents for the routes the console calls, at the commits
  that file cites. Nothing detects a kind the Operator adds later; the
  fixed sentence is what a person reads for it.
- **It answers in the section that asked.** A refused mint, a refused
  call, an unreachable service and an answer outside the agreed wire
  each disable that section's controls and say so. Teams, People,
  Bots and every garam read stay as they are, because no other
  section waits on a control service.

## Design system

**The foundation is built.** The tokens, fonts, theme, shell,
primitives and page templates exist
(`lib/design/src/styles/globals.css`, `lib/design/src/ui/`,
`lib/design/src/components/`, `platform-web/src/components/`,
`platform-web/src/app/console/_components/`). Each area's migration
lands under epic #1366, in its plan's order. Areas on the design system
are marked in the table above; until an area is, §What it serves
describes it as it is.
[ADR-0103](./adr/0103-the-console-has-one-design-system-and-asks-the-server-what-a-caller-may-do.md)
holds the full decision and the reason for each part. This section is
what a page owes once it is built on the system.

**Roster is built in part.**
[ADR-0113](./adr/0113-the-console-is-roster-one-policy-shaped-ui-where-people-and-agents-are-members.md)
replaces ADR-0103's grouped sidebar, its set of pages and its hiding
of a denied action, and
[ADR-0116](./adr/0116-people-and-agents-are-listed-apart-under-organization-and-a-page-explains-only-what-is-not-self-evident.md)
replaces its Members list and its sidebar, which
[ADR-0204](./adr/0204-the-console-menu-is-home-projects-bots-and-people-and-teams-and-the-rest-sits-in-organization-settings.md)
replaces in turn, as
[ADR-0224](./adr/0224-the-console-sidebar-is-chat-documents-and-bots-and-settings-holds-the-rest.md)
replaces that one. Built (§What it serves):

- the sidebar, Home in place of the overview, and the palette that
  finds objects and the page's actions;
- People and Bots, two lists, each member's kind told by the shape
  of its mark (`platform-web/src/components/member-mark.tsx`);
- a uniform object header, the Detail template's mark and facts;
- Your access on the pages of a bot, a person, a team, a project,
  a policy and an operator
  (`platform-web/src/app/console/_components/your-access.tsx`): one line
  names what the caller may not do, and an expander holds each action's
  grant, or the permission a denied one lacks and who holds it, never
  the reason the inactive control already gives;
- Clusters.

Your access is asked in one permission check for the page's actions,
which the page reads its own controls from too, then one explanation
per action, in parallel, and who holds an action only where the
service denied it, first page alone. It reads the grounds the policy
service names from the organization down to the caller, names a
policy the caller cannot read by its identifier alone, and falls back to the check's answer where an
explanation fails. A bot's page makes 11 requests to garam, five
of them Your access's: more where a hosted operator's control service is
asked or an action is denied, beside the shell's own reads.

**The shared Teams screen and its seats draw only the actions the caller may take**
([ADR-0424](./adr/0424-the-teams-screen-and-the-seats-on-it-draw-no-action-the-caller-may-not-take.md)).
A button is drawn once the server has answered, a failed check is no
refusal, and a failed read is said without hiding what was read. The
seats of garam ADR-0394 have no page of their own: the Teams screen
shows those no bot is in beside its teams and, where there is a seat,
every seat above its list of bots, adding one being in that list's ⋯
menu, and a member's "Bots" page shows the same list. A seat request,
changed instructions and an application are answered in the desktop
app.

**With no team open, the console draws the Teams screen itself**
(`teams/_components/teams-home.tsx`), from the shared screen's parts:
each team at the top as a block of what is managed of it (its line, its
members, its subteams and its bot seats), or the shared list of the
teams. Blocks are one width, as tall as the others of their row, and
keep the height of a row that has nothing to say. A team's page and the
lists of people and of bots stay the shared screen.

Unbuilt:

- a denied action kept visible as an inactive control everywhere:
  People and Bots keep their denied actions so
  (`platform-web/src/app/console/_components/inactive-button.tsx`), and
  the other pages still leave theirs out;
- replacing the host of a bot an operator holds, which its control
  service performs (ADR-0107).

Until those are, the role-aware rules below and under §What it does
not decide are the console as it runs. The design page that drew
Roster is reference material, not a specification, and none of its
mockups is kept in this repository:
https://claude.ai/artifact/6fgTkEzZgDxq8UBoHe9nsa (v2, §Roster and
§Recommendation, read 2026-10-18). The visual system below stays as
it is under Roster.

- **Principles.** Content over chrome, one accent, mono and copyable
  identifiers that are never a title, friction only for secrets and
  destruction, keyboard first, Korean and English equally first-class,
  and no raw server string on screen.
- **Language.** A screen is in the language of the `garam-locale`
  cookie, which the account menu sets. Where nothing was chosen, the
  console's screens are in English
  ([ADR-0474](./adr/0474-the-garam-console-has-a-frame-of-its-own-and-is-in-english-until-a-person-chooses.md))
  and every other screen follows `Accept-Language`
  ([ADR-0256](./adr/0256-platform-web-takes-its-language-from-one-cookie-then-the-browser-and-words-its-screens-from-one-catalogue.md);
  `platform-web/src/lib/locale.ts`).
- **Tokens.** These are oklch tokens on `@theme`, in light and dark:
  - cool-grey neutrals;
  - one indigo accent, on the focus ring and the brand; a screen's
    one filled button is near-black on light and near-white on dark,
    `--primary` set to the foreground in each app's
    `src/styles/primary.css`
    ([ADR-0361](./adr/0361-a-screens-one-filled-button-takes-no-colour-and-the-site-speaks-the-browsers-language.md));
  - ok, warn, danger and info status colours, the accent for work under
    way, and status is always a dot plus a label.

  Pretendard Variable is the UI face and Geist Mono the face for
  identifiers, keys, JSON and timestamps. The site preloads
  Pretendard's Latin subset and sets no text before it arrives
  (ADR-0361). Radius grows from control to
  card to dialog, density is 36px rows and 32px controls, icons are
  Lucide at a 1.5 stroke, and motion is short, transform and opacity
  only, and off under reduced motion. Page titles are 24px, tables and
  secondary text 13px, a group title 13px semibold in normal case, and
  the 12px caption is for number badges alone. The console's pages
  are set at a normal density over that (ADR-0355): page titles 28px,
  section titles 16px semibold, and table rows 48px under a 40px
  header.

- **Shell.** It is ADR-0011's shell, extended:
  - one 240 pixel sidebar: the organization and the way to another at
    its top, search, the organization's menu as a tree, and the account,
    the Store and the app's settings at its foot (ADR-0355);
  - Roster's navigation (§What it serves);
  - the command palette on its shortcut; there is no top bar and no
    breadcrumb.

- **Density.** A page shows a sentence of explanation only where its
  action is not self-evident, and a one-line consequence lives in the
  dialog that confirms the action: a dialog given a `command` and no
  description says its consequence. Each page has one primary action,
  at the end of its header row
  (`platform-web/src/app/console/_components/page-header.tsx`). A table
  keeps the columns a reader acts on (ADR-0116).
- **Templates.** Every console page is a List, a Detail, a Settings
  page or a Wizard, as ADR-0103 §Page templates lays each out. A
  Detail page keeps every tab mounted and hides the inactive ones, so
  what a person typed in a tab, a refusal and an inline outcome
  included, is still there on return.
- **Primitives and patterns.** A page composes the primitives
  ADR-0103 lists rather than copying markup. It follows the patterns
  for a secret shown once (an invitation link is not one, ADR-0357),
  a destructive action, lifecycle stages, the
  operator onboarding wizard and feedback. Success
  shows inline, and a failure of a field or of one screen is said
  beside it; a failure of the whole app is said in a notice, and no
  failure in both places (garam ADR-0425).
- **A coming change of the terms.** From the publication of a new
  version of the terms and the privacy policy until 00:00 KST of the
  day it takes effect, every console page starts with one line that
  names the month and day and links both new texts, for a person in no
  organization too. It is a line of the page, above its content, not a
  notice of the stack. Closing it keeps it closed in that browser for
  that day; a change on another day shows again. The day is site-web's
  `EFFECTIVE_DATE`, and platform-web's copy is held equal to it by a
  test (`platform-web/src/lib/terms-change.ts`).
- **A change of the ways to sign in.** Every console page starts with one
  line about the newest way connected or disconnected in the last thirty
  days, on whichever sign-in it was done, which names the way and the day
  and leads to `/sign-in-methods`. Closing it keeps that change closed in
  that browser, and the one before it shows next
  (`platform-web/src/lib/sign-in-changes.ts`). It stands under the line
  about the terms.
- **Notices.** What a page does not keep where it happened (a change
  that can be taken back, and what Cowork says was done) stands in one
  stack at the bottom right, the design package's `Toaster`, which the
  console's layout holds
  (`platform-web/src/app/console/_components/console-toaster.tsx`), so
  one is still there on the page the person moves to. A refused act a
  notice stood for is said in that notice, under a title that says what
  was not done, and it stays until closed. An Undo lasts ten seconds, the
  app's too. Where the act is not sent yet, the ten seconds run while the
  notice is seen, and closing it, leaving the console or closing the tab
  sends it. Where it was sent, they run by the clock, so a late reverse
  writes over nothing changed since. Cowork's notices are dropped as the
  console is left or another organization is entered.
  Every write confirmed in a dialog goes through
  `platform-web/src/app/console/_components/action-dialog.tsx`, which
  stays open until garam answers, keeps a refusal until it closes and,
  for an act nothing undoes, asks for a typed name. A call garam's
  answer never comes back from, such as a Server Action's own POST
  answered 503 by a proxy, stays in that dialog, and in every other
  dialog that submits through a Server Action, as a refusal saying garam
  did not answer, so the change may or may not have been made and is to
  be checked before trying again. It does not close as if cancelled
  (`platform-web/src/lib/unsent-action.ts`, #1631).
  A read garam refused is
  said by `platform-web/src/app/console/_components/refused-read.tsx`,
  in one wording.
- **Component base.** shadcn/ui stays on Radix. Base UI is declined
  for now, for the reasons ADR-0103 §Component base gives.

## What a browser may do with an answer

`src/proxy.ts` of each app puts the headers on every answer but the
API's, from `src/lib/security-headers.ts`, which is where the sources a
page may load are written
([ADR-0446](./adr/0446-every-web-answer-says-what-a-browser-may-do-with-it.md)).
A script runs by the request's nonce or the theme script's hash, no page
is framed, and a published page (`/p/[token]`) is a document with no
script. `GARAM_PREVIEW_HOST`, where the deployment serves bots' screens,
opens the console to that host.

## Writing not yet saved

What a person has typed on a Cowork page and the server has not taken is
held in the tab's memory alone, so it goes where the tab is killed or
the machine loses power. Decided and not built
([ADR-0440](./adr/0440-the-browser-keeps-only-a-persons-unsaved-writing-on-a-cowork-page-sealed-under-a-key-the-server-gives-that-person-alone.md)):

- The browser keeps, in IndexedDB, only that difference of the title and
  lines, sealed under a key the server gives that member alone and the
  tab never stores.
- It is deleted once saved, at sign-out, for another account, once a
  loss of access or of the edit role is confirmed, and seven days after
  the last change.
- It is put back when the page is opened again, the body whole where
  every changed run has one place and shown to copy or discard where
  not.

## A tab of an older build

A deploy changes the ids of the Server Actions, so a tab opened before
it is refused. Both apps handle it in `src/lib/stale-tab.ts`, started by
`src/instrumentation-client.ts`:

- A refusal that follows the reader's own press loads the page anew,
  where nothing typed would be lost: a box inside `[data-draft-kept]`
  keeps its words in the browser. Otherwise a notice offers the load and
  the action is left unanswered, so the form stands as written. The
  refused request is never sent again.
- The page loads itself at most once in ten minutes, so old and new pods
  answering side by side cannot make it loop.
- Moving between pages needs nothing of the apps: Next loads the page
  whole where the server's build differs from the tab's
  (`deploymentId`, which the image takes from `IMAGE_REVISION`).

The console holds a tab nobody is pressing to the same rules:

- Once one action is refused, the tab sends no other: what calls on a
  timer is refused there, without asking.
- The notice is offered, and the page is loaded as the tab is next
  returned to, where nothing written would be lost by it.
- A screen that holds writing only it knows of says so
  (`keepsWriting`), as a Cowork page does for what the server has not
  taken: writing this browser keeps allows the load, and writing it does
  not keep stops the load, with the notice saying it is not saved and
  offering to copy it.

## A connection lost in the middle

A change of network can cut a call whose request has already reached the
server. The console takes no such call for a screen:

- A Server Action's answer is handed to Next only once all of it has
  arrived (`src/lib/whole-answers.ts`), so a cut fails the call rather
  than the rendering of its answer, and every caller answers the failure
  in place (`src/lib/unsent-action.ts`).
- What asks on a timer lets more turns pass after each failure in a row
  (`src/lib/backing-off.ts`), and asks at once as the reader returns.

## What it does not decide

The boundary is as much of the responsibility as the contents.

- **Not the chat with a PC's bots.** It is used from the desktop and
  phone apps, and there is no screen for it in a browser
  ([ADR-0468](./adr/0468-employees-reach-their-bots-from-the-desktop-and-phone-apps-and-no-browser-is-a-device.md)).

- **No authorization decision; it asks the server instead.**
  `platform-web/src/proxy.ts` sends a request to `/console/*` carrying
  no session cookie to the site's `/login`, and that is a fast path
  rather than a gate: a cookie can be expired or revoked, so the
  console verifies the session against `/v1/me`, and a 401 from any read
  sends the visitor to sign in regardless. Every org-scoped decision
  belongs to the policy service
  ([ADR-0002](./adr/0002-iam-style-policy-model.md),
  [authz.md](./authz.md)).
  - **The console asks the server whether the caller may take an
    action.** It asks through a permission-check API that answers
    from the check enforcement runs: authz `Check`, or the policy
    service's current decision for an action a mint or a delegation
    write decides, asked as a probe so that a
    check records no denial. It answers unknown only where a mint's check
    allows and the grant is left to decide
    ([api-surface.md](./api-surface.md) §What decides the rest). It
    hides or disables what the answer denies. The server still
    enforces every write, so a refusal that is reached still renders.
  - **An unanswered check shows the control.** The console infers no
    permission from a role it read
    ([ADR-0103](./adr/0103-the-console-has-one-design-system-and-asks-the-server-what-a-caller-may-do.md) §Role-aware UI).
  - **Asked once per page.** The API is `checkPermissions`, asked
    through `platform-web/src/lib/permission-check.ts` (§How it reaches
    garam). Each migrated page asks `checkPermissions` once for every
    write it offers. A form on a page that does not ask, and that the
    API will refuse, still renders and is refused.
- **Mints no identity and holds no credential.** No GRN, no session, no
  certificate, no invitation token originates here. The session is a
  server-side row and the cookie carries an opaque token whose hash
  alone is stored, so there is nothing here to read or forge
  ([ADR-0005](./adr/0005-server-side-sessions.md)); an invitation is
  the token itself, and possession is the whole of the claim
  ([ADR-0006](./adr/0006-invitation-tokens.md)).
- **Serves no secret's value.** No surface does, and
  [ADR-0036](./adr/0036-a-secret-in-garam-is-a-reference-not-a-value.md)
  names the console when it says so.
- **Owns no schema.** `platform-web/src/types/api.ts` is generated from
  garam's `api/openapi.yaml`, so a change to what an operation carries
  starts in the specification and arrives here (ADR-0004, ADR-0019).
- **Its probes read nothing outside the process.** Neither answer
  reads the API or the filesystem, so a backend outage takes no replica
  out of rotation
  ([ADR-0023](./adr/0023-web-probes.md)). A process with no
  `GARAM_API_URL` is not ready: every request, the probes included,
  answers 500 (§How it reaches garam; ADR-0150). Reporting an outage
  is the reading surfaces' job and not the probes': `/login`,
  `/register` and every console section that reads render a notice in
  place of what they could not fetch.
- **Reaches no listener but one.** The machine listener is a separate
  process on separate credentials
  ([ADR-0017](./adr/0017-machine-process.md)); nothing here holds key
  material or speaks to it, and bringing the application up locally
  needs no certificate.

## Its own toolchain and gate

`make -C platform-web ci` is the gate, and `make ci` runs it with every
other module's, so the one name covers both toolchains. In order:
`install`, `format`, `lint` (which also typechecks), `test`, `build`,
`check-gen`.

Three things are outside it. `make -C platform-web e2e` runs the
Playwright specs in `platform-web/e2e/` against a real built
application, a real backend and a real Postgres, so it needs
infrastructure the gate does not start. `make web-image-e2e`'s subject
is the image a release publishes rather than this tree's application,
and it runs that image, so it needs a container runtime the gate never
asks for. `make install` is a prerequisite rather than a check.

Tests are in two locations by decision, not by accident: Vitest owns
the tests colocated under `platform-web/src/`, Playwright owns
`platform-web/e2e/`, and each config names the other's territory so
neither collects the other's files (ADR-0009,
`docs/convention/stack-nextjs.md` §12. Testing — three layers, two
locations).

## Not established

- **Whether a responsibility document is owed per domain or per index
  entry.** `#605` records that the line defining what "Every domain or
  concern has a responsibility document" binds
  differs from the template garam adopted it from, and that the two
  readings point at different files. This document is owed under
  either, so nothing here turns on the answer, and nothing here
  presumes one.
- **The browser end of watching a bot.** garam's half is built and
  [ADR-0022](./adr/0022-watching-an-agent.md) puts a browser at one end
  of the stream, reading it as it arrives and seeing only from when it
  opened. No console route opens one, so the view that ADR describes
  does not exist yet, and where it would live is undecided.
- **Which ADR holds the sign-in page's provider discovery.** The
  behaviour is live and is stated under §What it serves.
  [ADR-0010](./adr/0010-dev-auth-provider.md) decided it, and
  [ADR-0044](./adr/0044-the-development-only-sign-in-provider-is-removed.md)
  superseded that ADR to remove the second provider without carrying
  the discovery decision either way — so what the application does
  rests on a decision whose ADR is superseded.
  `site-web/src/features/auth/api/list-providers.ts` and
  `site-web/src/app/(auth)/login/page.tsx` both cite ADR-0010 for it.
- **What the application promises a visitor across versions.** Nothing
  records it, and [api-surface.md](./api-surface.md) §Not decided
  records the same absence for the API it calls.
- **Who answers for a bot.** ADR-0113 leaves open whether a bot
  carries an accountable person, as Entra Agent ID's sponsor does.
  garam holds no such field, and since ADR-0118 no definition's
  `definedBy` either, so a bot's page names nobody.
- **Where the chat, documents, products and Store screens read from.**
  Mockup 8 draws them in the organization's menu and the rail, and the
  platform has no API for any of them, so the console offers no entry
  for them until one exists
  ([ADR-0260](./adr/0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)).
- **Where Home's feed and the shared timeline are read from.** Audit
  records message sends alone, with no read route
  ([audit.md](./audit.md)). Watching a bot keeps nothing
  ([ADR-0022](./adr/0022-watching-an-agent.md)). Nothing records a
  membership or policy change for a reader, so ADR-0113's
  timeline has no source yet.

## Decisions this rests on

The decisions the state above is made of. An ADR that changes what the
application serves, what it reaches, or what it may not decide belongs
on this list, which is the quickest test of whether a change is one
this document owes an update.

These decide the application itself:

- [ADR-0272](./adr/0272-the-desktop-and-the-console-show-the-store-as-a-shop-window-a-product-an-order-and-my-orders-and-an-organizations-products-read-from-the-platform.md) — the Store on the
- [ADR-0275](./adr/0275-an-order-carries-attached-documents-and-result-files-a-product-carries-a-kind-and-a-duration-and-the-store-shows-how-it-is-made-and-whose-turn-an-order-waits-for.md) — files on an order, a kind and a duration, how a product is made, and whose turn an order waits for
  rail: the shop window, a product, an order and my orders
- [ADR-0446](./adr/0446-every-web-answer-says-what-a-browser-may-do-with-it.md)
  — what a browser may do with an answer of the console or the site
- [ADR-0009](./adr/0009-web-frontend.md) — a Next.js application in
  `platform-web/` in this repository, reaching the API through a
  same-origin `/api/*` rewrite, with three test layers
- [ADR-0011](./adr/0011-console-shell.md) — the console is a sidebar
  shell over `Organizations → organization → section`, and prints no
  GRN
- [ADR-0023](./adr/0023-web-probes.md) — the application answers the
  same two probes as every other process, as route handlers, reading
  nothing
- [ADR-0072](./adr/0072-the-console-presents-a-group-as-a-team-with-a-page-of-its-own.md)
  — the console names groups teams and members people, and a team has
  a page of its own below the Teams section
- [ADR-0074](./adr/0074-an-operator-carries-a-name-and-description-and-the-console-gives-it-a-page-of-its-own.md)
  — operators are listed by name and have a page of their own below the
  Places section, and the identifier stands beside a name wherever
  the name alone could be ambiguous
- [ADR-0075](./adr/0075-an-agent-is-started-from-a-template-copied-once-and-carries-a-name-of-its-own.md)
  — a new bot starts from a template copied once
- [ADR-0088](./adr/0088-garams-agent-templates-are-retired-read-only-and-not-imported.md)
  — garam's own templates are retired records the console offers as no
  start; since ADR-0116 it shows none of them
- [ADR-0090](./adr/0090-garam-accepts-no-new-agent-definition-and-keeps-the-ones-it-holds.md)
  — the console offers no form that sends garam a definition, and a
  new bot is created through the control service
- [ADR-0118](./adr/0118-every-legacy-path-goes-now-with-nothing-migrated-and-the-certificate-path-goes-with-them.md)
  — garam holds no bot definition
- [ADR-0119](./adr/0119-a-managed-agent-carries-a-display-name-on-its-own-record-set-at-creation-and-renamed-on-agent-rename.md)
  — a bot carries the name the organization gave it, which the
  console shows in place of its identifier where it has one
- [ADR-0103](./adr/0103-the-console-has-one-design-system-and-asks-the-server-what-a-caller-may-do.md)
  — one design system, of principles, tokens, shell, page templates,
  primitives and patterns, and a console that asks the server what a
  caller may do rather than rendering what it will refuse; the
  foundation and the permission check are built, and the areas on the
  design system are marked under §What it serves
- [ADR-0424](./adr/0424-the-teams-screen-and-the-seats-on-it-draw-no-action-the-caller-may-not-take.md)
  — the shared Teams screen and its seats draw only what the caller may
  do
- [ADR-0113](./adr/0113-the-console-is-roster-one-policy-shaped-ui-where-people-and-agents-are-members.md)
  — the console is Roster, one UI shaped by the caller's policies,
  with a Home, people and bots as members, and a Your access panel
  on every object page; it replaces ADR-0103's navigation, its set of
  pages and its hiding of a denied action, and is built in part
- [ADR-0116](./adr/0116-people-and-agents-are-listed-apart-under-organization-and-a-page-explains-only-what-is-not-self-evident.md)
  — People and Bots are two lists under Organization, beside Teams,
  Permissions, Operators, Hosts and Settings, and a page explains only
  what is not self-evident, with one primary action; it supersedes
  ADR-0113's Members list and its sidebar
- [ADR-0204](./adr/0204-the-console-menu-is-home-projects-bots-and-people-and-teams-and-the-rest-sits-in-organization-settings.md)
  — operators, hosts and app instances are one list of places; its
  sidebar, which superseded ADR-0116's, is superseded by ADR-0224
- [ADR-0224](./adr/0224-the-console-sidebar-is-chat-documents-and-bots-and-settings-holds-the-rest.md)
  — the sidebar is Chat, Documents and Bots, and Settings holds every
  other section; it supersedes ADR-0204's sidebar; its sidebar is
  superseded by ADR-0260
- [ADR-0292](./adr/0292-a-spaces-menu-is-chat-inbox-cowork-and-bots-for-the-person-and-cowork-products-bots-and-people-for-an-organization-with-icons-from-one-lucide-set.md)
  — the organization's menu is Cowork, Products, Bots and People, Admin
  apart; Chat and Documents leave it; every icon from one Lucide set;
  it amends ADR-0260's, ADR-0274's and ADR-0277's menu
- [ADR-0354](./adr/0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)
  — the menu lists Chat, Inbox, Cowork and Bots, then Products and
  People apart, Admin at the bottom, and no floating Chats; New bot and
  Register a cluster are each one button; settings fold the rest into
  Advanced; a new Cowork page opens to writing; an empty part is left
  out or said once; it amends ADR-0292's web menu, ADR-0276's dock and
  ADR-0113's Home sentence
- [ADR-0405](./adr/0405-the-connectors-screen-is-a-list-of-clusters-and-no-fold-collects-what-has-no-place.md)
  — Bot clusters is one list; model routes, plugin registries, trusted
  signers and the connector program have no screen; no fold is called
  Advanced; it supersedes ADR-0354 decision 5
- [ADR-0274](./adr/0274-an-organization-has-a-chat-between-its-members-and-bots-that-the-console-shows-first-in-its-menu.md)
  — Chat is the first entry of the organization's menu; it amends
  ADR-0260's menu
- [ADR-0277](./adr/0277-an-organization-keeps-documents-in-folders-that-members-edit-together-and-the-console-lists-them-second-in-its-menu.md)
  — Documents is the second entry of the organization's menu; it amends
  ADR-0260's menu
- [ADR-0300](./adr/0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md)
  — Documents' routes, section and `documents.*` words go, its documents
  being Cowork pages, canvases and drawers; a canvas node is drawn page
  by page and changed on the desktop; it amends ADR-0277 and ADR-0292
- [ADR-0285](./adr/0285-the-console-edits-a-canvas-node-with-the-excalidraw-editor-the-desktop-uses-and-saves-it-over-the-version-it-opened.md)
  — a canvas node is edited in Cowork with the desktop's Excalidraw
  editor, opened by Edit canvas and saved over the version it opened;
  `/excalidraw/fonts` serves its fonts; it supersedes ADR-0300's point 5
- [ADR-0395](./adr/0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
  — the lists of every organization, the status told as it changes and a
  task done by one's own bot, not built
- [ADR-0278](./adr/0278-an-organization-shows-whether-its-members-and-bots-are-online-and-what-each-was-given-to-do.md)
  — People shows presence dots and a person's Working on; it amends
  ADR-0271's People
- [ADR-0279](./adr/0279-a-registered-bot-reports-its-own-presence-with-its-credential-and-its-page-shows-its-dot-and-what-it-was-given.md)
  — an active registered bot's page shows its dot and Working on; People
  draws no dot on a bot
- [ADR-0280](./adr/0280-an-agent-reports-its-own-presence-under-its-execution-fence-and-a-member-sets-their-notifications-from-the-web.md)
  — People and a bot's page show the bot's dot; the app-settings
  gear sets the member's notifications
- [ADR-0271](./adr/0271-admin-holds-an-overview-members-bots-and-requests-and-people-is-a-directory-of-the-organizations-people-and-bots.md)
  — Admin lists Overview, Members, Bots and Requests; People is a
  directory of people and bots; it amends ADR-0260's Admin
- [ADR-0276](./adr/0276-a-registered-bot-chats-through-its-own-credential-and-the-console-shows-the-chats-in-a-dock-and-in-its-list-column.md)
  — the console shows the chats in a dock and in the list column under
  Chat; it amends ADR-0260's list column; its dock is superseded by
  ADR-0354
- [ADR-0355](./adr/0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md)
  — the shell is one sidebar with the organization at its top, search,
  the menu as a tree and the account, the Store and settings at its
  foot; pages are set at a normal density and Home shows its bots as
  cards; it supersedes ADR-0260's rail and drill-down; what Home shows
  is amended by ADR-0358 and what is unfolded by ADR-0384
- [ADR-0384](./adr/0384-only-the-menus-current-entry-is-unfolded-and-a-chat-is-a-pane-whose-messages-alone-scroll-with-a-face-on-every-bot-and-the-reason-no-answer-came.md)
  — the menu unfolds the current entry alone; a chat is a pane whose
  messages alone scroll; a bot is drawn by its face; a message with no
  answer says why; it amends ADR-0276 and ADR-0355
- [ADR-0358](./adr/0358-the-console-follows-the-desktop-a-dialog-opens-on-its-first-field-and-asks-before-dropping-writing-a-screen-stays-across-a-menu-click-and-an-organization-opens-on-today.md)
  — a dialog opens on its first field and asks before dropping writing;
  a menu click keeps the screen; Inbox is the members' mail; Home is the
  caller's today, or Chat; empty states are centred; the landing shows
  the app; the desktop's side is garam ADR-0364; it amends ADR-0116,
  ADR-0354 and ADR-0355; how an empty section's icon is drawn and how
  the landing is set are amended by ADR-0361; what Home shows is
  amended by ADR-0455
- [ADR-0455](./adr/0455-a-signed-in-visitor-opens-on-an-organizations-home-and-home-draws-three-groups.md)
  — `/console` opens the caller's only or last organization, and Home
  draws what waits for them, what the bots did and the documents that
  changed last; it amends ADR-0358
- [ADR-0361](./adr/0361-a-screens-one-filled-button-takes-no-colour-and-the-site-speaks-the-browsers-language.md)
  — a screen's one filled button takes no colour; the landing,
  download, sign-in and registration pages follow the browser's
  language; the landing shows the desktop at work; an empty section's
  icon sits on a neutral plate; it amends ADR-0103 and ADR-0358
- [ADR-0387](./adr/0387-clusters-apps-and-connections-are-one-connectors-screen-in-two-groups.md)
  — Clusters, Apps and App connections are one Connectors screen in two
  groups, services and bot clusters, with every old address leading to
  its place there; it amends ADR-0354
- [ADR-0260](./adr/0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
  — the shell is a rail of organization badges and a list column that
  opens on the organization's menu (Bots, People, Admin) and drills into
  an entry; it supersedes ADR-0224's sidebar; its rail and drill-down are
  superseded by ADR-0355

The rest bear on it without being about it:

- [ADR-0001](./adr/0001-grn-segments.md) — the identifier segment is
  what the API's paths take, which is what the console shows instead of
  a GRN
- [ADR-0002](./adr/0002-iam-style-policy-model.md) — the engine decides
  every org-scoped request, so the interface decides none and asks the
  server instead
- [ADR-0004](./adr/0004-openapi-first-api.md) —
  garam's `api/openapi.yaml` is the source of truth the client's types
  are generated from
- [ADR-0005](./adr/0005-server-side-sessions.md) — a session is a row
  and the cookie carries only a token naming it
- [ADR-0006](./adr/0006-invitation-tokens.md) — an invitation is a
  single-use token, and possession is the claim
- [ADR-0017](./adr/0017-machine-process.md) — the machine listener is a
  separate process this application never reaches
- [ADR-0019](./adr/0019-machine-openapi-spec.md) — one specification
  per listener, so the generated client carries no operation it could
  not call
- [ADR-0021](./adr/0021-liveness-and-readiness.md) — what the two probe
  paths mean, which ADR-0023 imports wholesale
- [ADR-0022](./adr/0022-watching-an-agent.md) — a watch is opened and
  closed by a browser, and the view is best effort rather than a record
- [ADR-0028](./adr/0028-oauth-state-is-a-server-side-record.md) — the
  callback a login lands on refuses a replayed state as unauthenticated
- [ADR-0030](./adr/0030-the-login-write-rate-is-bounded-at-the-store.md)
  — starting a login is refused once the live-state bound is reached,
  which the login page has to render
- [ADR-0035](./adr/0035-a-cross-organization-message-needs-both-organizations-consent.md)
  — a message crossed an organization boundary only where both
  organizations held a half of one relation, which was the Consents
  section; [ADR-0321](./adr/0321-chat-is-between-a-person-and-a-bot-bots-message-each-other-through-the-inbox-and-the-message-server-marks-where-a-sender-stands.md) removes the relation and the
  section
- [ADR-0036](./adr/0036-a-secret-in-garam-is-a-reference-not-a-value.md)
  — no surface serves a secret's value, the console named among them
- [ADR-0039](./adr/0039-a-version-tag-publishes-both-images-to-the-accounts-registry.md)
  — the application is one of the two published images; its API
  address was baked in at build time and is now read at start
- [ADR-0041](./adr/0041-a-password-is-garams-own-credential-verified-by-argon2id.md)
  — a password is garam's own credential, `/register` is invitation
  gated, and one refusal covers a wrong password and an unknown name
- [ADR-0042](./adr/0042-a-chart-is-the-description-of-a-garam-deployment.md)
  — the chart describes the deployment, and reads this application's
  environment names from `platform-web/src/env.ts`
- [ADR-0043](./adr/0043-a-workloads-account-is-named-by-a-value-and-the-chart-creates-none-by-default.md)
  — the web workload carries an identity of its own and reads no
  credential
- [ADR-0044](./adr/0044-the-development-only-sign-in-provider-is-removed.md)
  — the development-only sign-in button is gone, and local work has no
  way in but real credentials or the e2e seed
- [ADR-0045](./adr/0045-an-organization-registers-an-operator.md) — an
  organization registers an operator, which is a cluster in Places
- [ADR-0053](./adr/0053-an-agent-and-its-operator-report-state-on-the-machine-listener.md)
  — an operator and a bot each report a state elsewhere, and the two
  are what the Bots section reads and shows
- [ADR-0056](./adr/0056-a-published-web-image-is-bound-to-the-release-name-garam-and-make-ci-checks-the-binding.md)
  — the browser's `/api/*` address was fixed when the image was built;
  it is now read when the process starts, so a published image is bound
  to no release name; superseded by
  [ADR-0150](./adr/0150-a-web-image-reads-the-api-address-when-it-starts-and-a-published-image-is-bound-to-no-release-name.md)
- [ADR-0071](./adr/0071-a-development-image-shares-the-release-repository-and-its-tag-says-it-is-not-a-release.md)
  — a development build of this image is built from what the release
  builds, and is told apart by its tag
- [ADR-0094](./adr/0094-structural-rules-yield-only-to-what-a-framework-imposes.md)
  — `structure.md` governs what a module under `platform-web/src/` may
  import, so a feature reaches a sibling through its declared entry
  points and the stack file no longer refuses that edge
- [ADR-0134](./adr/0134-an-image-lives-at-its-publishing-repository-and-its-tag-says-what-a-build-is.md)
  — that development build lives in `garam/console`, beside the
  releases, and its tag tells the two apart
- [ADR-0169](./adr/0169-the-platform-relays-an-organizations-role-links-guardrails-and-permits-to-the-policy-service.md)
  — the console reads and manages an organization's role links,
  guardrails and permits through the relay, and the policy service
  decides each write
- [ADR-0176](./adr/0176-the-platform-relays-the-policy-services-audit-record-to-the-console-and-the-cli.md)
  — the console shows the policy service's audit record as an Audit
  section, offered unless the server denies `iam:audit.read`
- [ADR-0173](./adr/0173-the-console-writes-role-links-guardrails-and-permits-through-the-relay.md)
  — the console writes role links in a role form and guardrails and
  permits in a Cedar editor, each write asked on the organization
