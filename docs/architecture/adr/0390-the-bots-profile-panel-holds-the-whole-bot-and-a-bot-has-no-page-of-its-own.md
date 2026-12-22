# ADR 0390: The console's profile panel holds what a bot is, its long settings folded under it, and a bot has no page of its own

> Status: accepted
> Date: 2026-12-22

This amends
[ADR-0365](./0365-the-console-opens-a-bots-profile-from-bots-and-from-the-chat-header-and-bots-lists-every-bot-with-where-it-runs-while-start-and-pause-wait-for-the-place.md)
in decisions 2 and 8, and
[ADR-0369](./0369-the-bots-profile-is-the-desktops-panel-a-bots-row-stays-readable-at-390-pixels-a-chat-message-is-drawn-as-markdown-and-a-source-that-answers-5xx-is-said-not-fatal.md)
in decision 2, after sauce fixed the mockup the web's bot screens
follow.

## Context

- **A bot was looked at in two places.** The panel showed a name, a
  state and two buttons; what the bot is — its plugins, its workspace,
  what it used — was on a page of its own with tabs.
- **The page showed internal identifiers**, the bot's and its
  declaration's, which a member has no use for.
- **The panel's content waits on the server.** A role, a memory and a
  workspace are not in the list Bots and Chat already read.

## Decision

1. **The panel holds the bot.** Below the name, the state and the
   buttons it shows, open, Role, Memory (three pages and the count of
   the rest), Plugins as switches, Workspace and Status. Under them,
   folded: Ports, Screen, Model usage, and, for a bot garam holds a
   record of, Events, Execution and Status reports.
2. **Only what the server gives is shown.** A part that was refused,
   not answered or empty is left out. Memory is read only for a bot
   registered from a member's PC, the one kind garam's memory route
   answers for.
3. **The panel reads when it opens**, through one Server Action
   (`readBotPanel`), so a list of bots costs no more reads than before.
4. **The actions are Chat and ⋯.** The menu holds Settings, Rename and
   Copy ID. No identifier is drawn anywhere; Copy ID hands it over.
5. **A bot has no page.** `…/agents/{agent}` redirects to Bots with
   that bot's panel open. Its settings form and its plugin
   installation move to `…/agents/{agent}/settings`, reached from the
   menu, the Workspace pencil and the Plugins plus; `?tab=settings`
   and `?tab=plugins` redirect there.
6. **A control with nothing behind it is not drawn.** Role and Memory
   have no pencil, since the web edits neither.

## Rejected alternatives

- **Keeping the page for the long parts.** A bot would still be in two
  places, and the panel would lead away from the list or the
  conversation to say what the bot used.
- **Reading every panel's content with the list.** Bots would read a
  declaration, plugins and usage for each row to show one of them.
- **The plugin installation inside the panel.** Versions, options and
  removal need a screen's width.

## Consequences

- A link to a bot's page lands on Bots with the panel open, a link
  with `tab=execution` among them.
- The panel draws its parts after one round of reads, saying that it
  is reading them until then.
