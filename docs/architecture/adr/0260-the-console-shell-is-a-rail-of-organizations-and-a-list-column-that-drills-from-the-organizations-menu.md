# ADR 0260: The console shell is a rail of organizations and a list column that drills from the organization's menu

> Status: accepted; superseded in part by
> [ADR-0355](./0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md) (the rail and the drill-down)
> Date: 2026-12-13

Drafted for #2809, which Part of #2460 and the owner's mockup 8 specify
(`~/Documents/garam-frontend/2026-12-13-mockup-8/`, decisions 1 to 11).
0259 belongs to #2811, so this is 0260.
It supersedes [ADR-0224](./0224-the-console-sidebar-is-chat-documents-and-bots-and-settings-holds-the-rest.md)
in part, in one place: the sidebar of the console's shell.

## Context

- **What the owner decided** (mockup 8, #2460). A personal space and an
  organization's space are apart, and an organization's is where work is
  done rather than where it is administered. One left bar replaces the
  switcher-and-sidebar: a 64 pixel rail, then a list column that opens on
  the organization's menu and drills into the entry chosen. Settings is
  shown only on request, and its name for an organization is Admin, with
  a shield.
- **What ADR-0224 built.** A resizable sidebar holding the organization
  switcher, a reorderable menu, starred bots and one Settings list for
  everything else.

## Decision

1. **The rail is 64 pixels wide** and holds the garam mark, one badge per
   organization of the caller with the current one marked, the way to
   join or create another, and at its foot the account menu (theme,
   language, Sessions, Sign out) is split in two: the gear for the app's
   settings (theme and language, which belong to the browser) and the
   account (Sessions, Sign out). An organization the API did not list
   leaves the badges out and keeps both. A notifications setting is not
   offered: garam has no notifications to set.
2. **The list column opens on the organization's menu:** Bots, People
   and, for an owner or admin, Admin, which is pinned to the bottom of
   the menu. A caller whose role was not read, or not yet, is no
   administrator's: Admin stays out until the role reads `owner` or
   `admin`. An entry is left out where the
   server denies the caller every list under it, by the one permission
   check the organization's layout already makes. Opening an entry
   replaces the column with that entry's lists under a row "‹ name"
   that returns to the menu, and the entry's creating action at the row's
   end. Which entry a section belongs to is read from the pathname; the
   routes do not change.
3. **Admin lists the mockup's items first and holds the rest one level
   down under Settings:** Settings is the Admin list, and beneath it,
   indented, Groups, Projects, Places, Apps, Permissions, App access and
   Access log. Members is People's. Overview, Members, Bots and Requests
   of the mockup's Admin come with the screens that fill them. The
   sections' routes stand. The list column only hides what the server
   refuses; each route below answers a member itself:

   | Route          | The server's check                                               |
   | -------------- | ---------------------------------------------------------------- |
   | `/teams`       | `iam:group.read` on the groups list                              |
   | `/projects`    | `iam:project.read` on the projects list                          |
   | `/places`      | `iam:operator.read`, `iam:bot.read`, `iam:app.read` on its lists |
   | `/apps`        | `iam:app.read` on the apps list                                  |
   | `/permissions` | `iam:policy.read` on the policies list                           |
   | `/consents`    | `iam:consent.read` on the consents list                          |
   | `/audit`       | `iam:audit.read` on the audit records                            |
   | `/settings`    | `iam:org.update` and `iam:org.delete` on the writes it offers    |

   A refused read is said ("You can't view …") and never shown as an
   empty list; `admin-routes.test.tsx` opens each route as a member.

4. **The column belongs to an organization's pages.** Outside one (the
   organizations list, Sessions, an invitation) and inside one the
   caller does not hold, there is none. Below 768 pixels it is a sheet
   behind a button at the top of the rail.
5. **There is no top bar** (the owner's decision, #2809). The way back
   is the column's top row, which keeps the height and the underline a
   tab bar would have given it; the command palette stays on its
   shortcut (⌘K, Ctrl+K, `/`) with no control on screen, and its footer
   lists the keys. There is no breadcrumb and no tab bar on the web, as
   on the desktop: the column's "‹ name" row is the only way back, so
   the breadcrumb and the entry names pages handed to it are removed.
6. **The menu is not arranged by the reader,** and stars are gone. The
   arrangement and the stars lived in the browser alone and their only
   reader was the sidebar; the column's menu is three entries.
7. **Every word is from the catalogue** (ADR-0256): `shell.*` for the
   rail and the column, `nav.*` and `palette.*` for the command
   palette, in English and Korean, with a test that holds
   the pairing.

## Consequences

- **Chat, Documents, Products and the Store are not entries.** The
  platform has no API for any of them (nor for presence), so no screen
  can show real data; each API is its own issue, the screens merge
  first, and an entry is added with the API that fills it. The Store
  comes with #2810.
- **The Settings page's own navigation is gone;** Admin's list replaces
  it.
- **The resizable, collapsible sidebar and its cookies are gone.**

## Signs the decision was wrong

- **People look for Members under Admin.** It belongs in both.
- **Administrators keep opening one Admin list.** It belongs in the
  menu.

## Declined

- **Keep the sidebar and add the rail.** Two navigations over one
  console, the second duplicating the first.
