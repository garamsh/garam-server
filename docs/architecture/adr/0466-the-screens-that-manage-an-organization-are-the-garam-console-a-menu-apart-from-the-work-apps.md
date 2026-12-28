# ADR 0466: The screens that manage an organization are the garam console, a menu apart from the work app's

> Status: accepted
> Date: 2026-12-28

This supersedes in part garam ADR-0427 decision 1, for the web alone,
and amends decision 6 of
[ADR-0387](./0387-clusters-apps-and-connections-are-one-connectors-screen-in-two-groups.md).

## Context

- The web's settings held a person's own choices and every screen that
  manages the organization in one menu (garam ADR-0427).
- A person who only works met the organization's screens among their
  own, and one who manages it met them as a part of their settings.
- The owner confirmed the split of the web into the app a person works
  in and the garam console, with mockups of both.

## Decision

1. **The web has two menus.** The work app keeps its menu and its
   settings. The garam console holds the screens that manage one
   organization: members, permissions, the access log, connectors,
   skills, products and general, in that order, and it starts at
   members.
2. **The console is offered to whoever manages the organization,** by a
   row above Settings and by a row in the settings. Its menu takes the
   column on each of its screens, however the address was reached, with
   the organization at its top, changed there among those the person
   manages, and the way back to the app at its foot.
3. **A member who manages nothing is offered no console.** The
   organization's products stay in their settings.
4. **Nothing else moves.** Addresses, screens, the server's permission
   checks and the desktop app stay as they are. The server refuses what
   a person may not do, whichever menu drew the row.
5. **"App" ("앱") means the program on a desktop or a phone, and, seen
   from the console, the side a person works in.** This replaces the
   first sentence of ADR-0387 decision 6; the rest of it stands.

## Consequences

- The role the list of organizations answers decides what is offered,
  so no new server read is needed.
- The web's menus and the desktop's differ: the desktop keeps both
  groups in its settings.

## Signs the decision was wrong

- People who manage an organization look for its screens in the
  settings and do not find them.
- "App" is taken for the desktop program where the console says it.

## Options considered

- **The organization's group left in the settings.** It is what the
  mockups replace.
- **A second web app at another address.** It would move addresses and
  the session for a difference of menus.
- **Another wording for the way back.** The confirmed mockups say
  "앱으로 돌아가기".
