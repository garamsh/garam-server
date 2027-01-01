# ADR 0474: The garam console has a frame of its own, and is in English until a person chooses

> Status: accepted
> Date: 2026-12-28

## Context

ADR 0466 made the screens that manage an organization a menu apart,
drawn in the column of the work app's sidebar, with the way back to the
app at its foot. garam ADR 0476 leaves the console alone of the web's
screens for work, and the owner confirmed drawings of it: a product of
its own, with its own bar, menu and tables.

The console's managers read it in English unless they ask otherwise.
ADR 0256 takes the language from the browser wherever nothing was
chosen.

This changes ADR 0466's decisions 1 and 2 and ADR 0256's decision 1 for
the console's screens.

## Decision

1. **A console screen is drawn in the console's frame** for who manages
   the organization: a dark bar holding the company's mark, the
   organization, the search and the account; the menu in words beside
   the page; and where the page is above it. The work app's sidebar and
   top bar are not drawn there, and there is no way back to the app.
   A member's pages under the same addresses keep the app's shell.
2. **The menu is three groups:** People and access (Members, Teams,
   Permissions, Access log), Bots (Cluster bots, Skills, Connectors)
   and Organization (Products, Settings). A Services row goes before
   Products with its screen, after the server that turns a service on
   and off (garam ADR 0475 order 4) is deployed.
3. **A console screen is in the language the person chose, else
   English,** whatever the browser says. The choice is the same cookie
   and is made in the console's account menu. Every other screen of the
   web follows ADR 0256.
4. **The browser tab of a console screen reads "Garam Console".** A
   member's products page keeps the app's title.

## Consequences

- One document holds screens of two languages, so the language is
  picked by the address, and changes on a move between them.
- A member who opens a console address without having chosen reads the
  app's shell in English.
- The frame has no Help, since there is no address for it to open.

## Signs the decision was wrong

Managers in Korea keep switching the console to Korean, or people look
for the way back to the app.
