# ADR 0261: The desktop shell is a rail of spaces, a drill-down list column, a tab bar and a floating chat dock

> Status: accepted
> Date: 2026-12-13

Drafted for #2805. The number is taken for #2814 by the PM's reservation
after #2811 (0259) and #2812 (0260).

## Context

- **What the owner decided** (mockup 8, with the changes of mockup 9 for
  the Store). The desktop's sidebar, one list of entries beside one
  content column, is replaced by a shell of four parts, so that a person
  who belongs to several organizations sees which one a screen is of.
- **What the core holds.** The core keeps the organizations the PC
  joined and one current organization (ADR-0225); every screen of the
  page reads and writes through it. A space of the shell must not be a
  second copy of that choice.
- **What the sidebar did.** It also kept stars, an order of entries and a
  width in local storage. The mockup has none of these.

## Decision

1. **A rail of 64 pixels names the spaces.** The garam mark, the
   person's own space (You), one badge for each organization joined with
   the one shown marked, a + to join or create an organization, the
   Store where an organization is joined, and at the bottom the gear
   for Settings and the account menu.
2. **A space is the core's current organization.** Choosing a badge calls
   `chooseOrganization`; You is the choice of none. The page keeps no
   space of its own.
3. **A column of 260 pixels shows a space's menu, then drills down.**
   You has Chat, Documents, Bots and Inbox. An organization has Chat,
   Documents, Products, Bots and People, for every member, and an
   owner or admin also Admin, last. Picking a menu shows that screen's list in the column
   under a top row, as tall as the tab bar, holding a back arrow to the
   menu. The lists of Chat and Bots are placed in the column; the other
   screens keep their list in the screen.
4. **A tab bar keeps each screen opened,** by its space and menu, closable
   from the second on; closing the one shown shows its neighbour. The
   tabs live in the page and are not stored.
5. **A chat dock floats at the bottom right.** It starts collapsed, lists
   the bots, opens one as a room, and opens it in Chat. It is not shown
   on an organization's Chat and is shown on Bots.
6. **The sidebar's stars, order, hiding, width and collapse are
   removed,** with their local storage. Nothing is migrated: the keys are
   left unread.
7. **The Store entry of the rail opens the Store screen,** which #2810
   builds; until then it opens the products of the organization shown,
   or of the first joined.

## Consequences

- A person sees at a glance which organization a screen is of, and
  moves between them in one click.
- A person loses the stars and the order they set; no replacement is
  decided here.
- The page holds one more structure, the open tabs, and none that
  disagrees with the core about the space.

## Signs the decision was wrong

- People keep asking for the starred chats and documents back.
- A screen shows one organization's data while the rail marks another,
  which would mean the tabs and the core's current organization drifted.
- The drill-down is skipped by people who open the same screen every
  time, and ask for the menu to stay shown.
