# ADR 0224: The console sidebar is Chat, Documents and Bots, and Settings holds the rest

> Status: accepted; superseded in part by
> [ADR-0245](./0245-cowork-is-removed-and-documents-chat-and-mail-take-its-role.md) (the Chat and
> Documents entries) and by
> [ADR-0260](./0260-the-console-shell-is-a-rail-of-organizations-and-a-list-column-that-drills-from-the-organizations-menu.md)
> (the sidebar)
> Date: 2026-12-11

Drafted for #2460, whose body is the specification. It supersedes
[ADR-0204](./0204-the-console-menu-is-home-projects-bots-and-people-and-teams-and-the-rest-sits-in-organization-settings.md)
in part, in one place: the sidebar, with the People & teams tabs and
the set of pages under Organization settings. Places as one list and
the redirects stand.

## Context

On 2026-12-11 the owner decided (#2460) that the desktop app and the
console share one left sidebar, so that what a person sees first is
simple and the detailed settings sit one level down.

## Decision

**The sidebar is, from the top:** the organization switcher with the
button that hides the sidebar; Chat, Documents and Bots; Edit menu;
Starred; Settings; the account row.

**Chat and Documents are cowork's,** another app, so they are plain
links to the organization's workspace there, offered only where cowork
is served.

**The specification's Inbox is not offered.** It is mail, which the
console has none of.

**A person arranges the menu.** Edit menu reorders and hides entries.
The arrangement and the starred bots are kept in the browser, the
latter per organization and per signed-in person.

**The sidebar is resized** between 200 and 360 pixels by its edge,
collapses to a 64 pixel rail when dragged below 150 or on Ctrl+B, and
the server renders the width and state a cookie holds.

**Settings is one list in two groups,** told apart by a mark and a rule
rather than a title: the visitor's own (Sessions), marked by their
avatar, then those of the organization on screen, marked by its badge:
General, Members, Groups and leads, Projects, Permissions, Places,
Apps, App access and Audit log. It changes no organization; the
switcher does, and each page names it at the top right as
"Organization · <name>". The footer's Settings stays where every
organization section is denied, and leads to the visitor's own.

**Members and Groups and leads are the desktop app's names** for what
the console called People and Teams, so one thing has one name in both.
Their routes and the words for one entry (a person, a team) are
unchanged. Places keeps its name: the desktop app has no section for
it. Projects keeps its name too: the owner decided on 2026-12-12 that
products move to a Store menu item (#2460 section 8), which a later
change makes.

**Home has no menu entry.** The switcher's entry for an organization
and the breadcrumb lead to it.

**A section the server denies the caller is left out,** as before.

## Consequences

**Members, Groups and leads, and Projects are one click further.**

**An arrangement or a star does not follow a person to another
browser.** No API keeps it. A starred bot's name is the one its page
last showed in this browser.

**Chat and Documents leave the console.** cowork draws its own
navigation, and the sidebar does not follow there.

## Signs the decision was wrong

- **People open Projects or Members daily.** They belong in the menu.
- **People ask for their stars on a second device.** They belong on the
  server.

## Declined

- **Keep Home in the menu.** The specification names the entries, and
  the switcher already leads there.
- **An Inbox entry leading to cowork's tasks.** Tasks are not mail, and
  the name would promise what is not there.
