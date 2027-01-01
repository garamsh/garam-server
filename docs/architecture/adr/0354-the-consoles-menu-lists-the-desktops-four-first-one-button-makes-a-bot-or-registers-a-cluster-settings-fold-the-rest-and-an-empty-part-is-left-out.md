# ADR 0354: The console's menu lists the desktop's four first, one button makes a bot or registers a cluster, settings fold the rest, and an empty part is left out

> Status: accepted; amended by
> [ADR-0355](./0355-the-console-is-one-sidebar-with-the-organization-at-its-top-its-menu-as-a-tree-and-search-and-its-pages-are-set-at-a-normal-density.md) (Home's parts);
> its menu superseded by
> [ADR-0395](./0395-a-status-is-what-a-runner-last-said-while-its-lease-holds-every-organizations-list-is-read-one-organization-at-a-time-and-an-errand-is-the-whole-of-what-a-personal-bot-may-do-there.md)
> and garam ADR-0398, not built; its decision 5 superseded by
> [ADR-0405](./0405-the-connectors-screen-is-a-list-of-clusters-and-no-fold-collects-what-has-no-place.md);
> its decision 3 amended by
> [ADR-0487](./0487-a-member-is-added-on-one-page-which-shows-the-invitation-link-it-made-until-the-page-is-left.md)
> (where a cluster hosts bots, the page is the add member form)
> Date: 2026-12-21

Drafted for garam#3189, the UI and UX review of the console. The
decision is the owner's:
[결정 (sauce, 2026-12-20, cupa 정리)](https://github.com/garamsh/garam/issues/3189#issuecomment-7888921264),
which took cupa's recommendation for B2, B3, B4, B5, B11 and B13 of
the review's section (b). It amends
[ADR-0292](./0292-a-spaces-menu-is-chat-inbox-cowork-and-bots-for-the-person-and-cowork-products-bots-and-people-for-an-organization-with-icons-from-one-lucide-set.md)
decisions 2 and 4 for the web,
[ADR-0276](./0276-a-registered-bot-chats-through-its-own-credential-and-the-console-shows-the-chats-in-a-dock-and-in-its-list-column.md)
in its dock, and
[ADR-0113](./0113-the-console-is-roster-one-policy-shaped-ui-where-people-and-agents-are-members.md)
in Home's generated sentence. Their other decisions stand.

## Context

- **The web and the desktop listed different menus.** The desktop's
  person lists Chat, Inbox, Cowork and Bots (ADR-0292 decision 1); the
  web lists an organization's Cowork, Products, Bots and People, with
  Chat reached only from a floating Chats button that covers other
  buttons (review A8, B2, B3).
- **Two buttons made a bot and two registered a cluster.** The Bots
  page offered "Declare a bot" and "New bot", and both stopped where the
  organization had no cluster. Places offered "Register a cluster", a
  link to Apps, and "Connect a cluster", a dialog that asked for two
  identifiers before anything else (B4, B5).
- **Organization settings put model routes, plugin registries and
  trusted signers beside the name,** each with a paragraph, on a page
  most people open to rename the organization (B11).
- **A new Cowork page opened on its drawer,** and writing it took a
  second click on the page (B13).
- **Empty screens said the same thing twice.** Home opened with a
  sentence generated from its parts ("Nothing is waiting on you. You
  are in no group here. Nothing you can read is failing.") and each part
  then said it again (the owner's note on the console's text, 2026-12-20).

## Decision

1. **An organization's menu lists Chat, Inbox, Cowork and Bots, then
   Products and People set apart below them, and Admin at the bottom**
   for an owner or admin (`SHELL_MENU` in
   `platform-web/src/app/console/_components/shell-menu.ts`). The web
   keeps no Inbox of its own: the entry opens the organization's Home,
   whose first part is what waits on the caller. This decides the
   entries and their order only; how an entry's lists are shown is
   decided apart, after the owner's mockup.
2. **No floating Chats button sits over the page.** Chat is the menu's
   first entry and its list column is the way to a chat.
3. **New bot is the one button that makes a bot,** and its page asks
   only what the organization's setup leaves open: where a cluster of
   it hosts bots, the bot is declared there with its engine and model
   folded under one heading with their defaults; else, where it
   registered an operator, the control service's template wizard runs;
   else it has no cluster, and the page recommends making the bot on
   the person's PC, with the app's download first and registering a
   cluster beside it. `…/agents/declare` sends a saved link to
   `…/agents/new`.
4. **Register a cluster is the one button that adds a cluster,** and it
   asks a name alone: the connector's new instance is created and shows
   the token its chart installs with, its identifier given by garam.
   Where the connector is not installed the same button leads to its
   page to install it. The Operator registration dialog, which asks the
   two identifiers, opens only from `?connect`, the link a cluster's own
   setup sends a person to.
5. **Organization settings hold General and the danger zone, and one
   folded Advanced section** with the organization's identifier, its
   model routes, its plugin registries and its trusted signers, each
   under its own heading.
6. **A new Cowork page opens on its own page with its body being
   written.** Every other type stays where it was made.
7. **An empty part of a console page is left out or said in one short
   line, never twice.** Home shows no generated sentence; a new
   organization's next steps, New bot and inviting a member, come first;
   Needs you says in one line that nothing waits; Your groups and Worth
   a look are left out where they hold nothing, and said where their
   read was refused or not answered. A description sits under a title
   only where the title alone does not say what the page is for.

## Consequences

- The web's menu names the desktop's four in the desktop's order, so a
  person moving between the two meets the same first entries.
- The chat dock's component and its words are gone; the Chat list
  column is the one list of chats.
- An organization with no cluster meets a way forward on New bot rather
  than a refusal, and the review's B4 path through Places, Apps and an
  instance shortens to one dialog.
- Registering an Operator pair stays possible for a cluster whose setup
  links to it, and is offered nowhere else.
- ADR-0113's Home keeps its parts and loses its generated sentence,
  which repeated them.
- The menu's tree and search shape is not decided here.
