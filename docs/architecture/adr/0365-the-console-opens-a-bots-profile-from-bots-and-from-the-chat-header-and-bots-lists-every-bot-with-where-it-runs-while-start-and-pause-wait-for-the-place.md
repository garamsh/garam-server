# ADR 0365: The console opens a bot's profile from Bots and from the Chat header, and Bots lists every bot with where it runs, while Start and Pause wait for the place

> Status: accepted
> Date: 2026-12-21

This records the web's side of garam
[ADR-0365](https://github.com/garamsh/garam/blob/dev/docs/architecture/adr/0365-a-bot-is-talked-to-in-chat-alone-and-bots-lists-every-bot-of-a-space-in-one-table-whose-row-opens-the-profile-the-chat-header-opens.md),
which Cupa decided with sauce's feedback and the desktop built in
garamsh/garam#3229: a bot is talked to in Chat alone, and Bots lists
every bot of a space in one table whose row opens the profile the Chat
header opens. It amends
[ADR-0116](./0116-people-and-agents-are-listed-apart-under-organization-and-a-page-explains-only-what-is-not-self-evident.md)
in what Bots lists and where its rows lead, and
[ADR-0303](./0303-a-person-chats-with-the-bots-an-organization-placed-on-a-cluster-that-iam-bot-chat-allows-through-the-organizations-chat.md)
in where a cluster bot's row leads.

## Context

- **Bots led into Chat.** A cluster bot's row linked to its chat; an
  operator's bot opened its page; a bot registered from a member's PC
  was not in Bots at all (it was under Registered bots and People). The
  Chat header was a name with nothing behind it.
- **Where a bot runs was plain text**, the place's name, with nothing
  that told a member's PC from a cluster of the organization.
- **A failed read of a bot list was dropped**, so a table could read
  as complete with a source missing.
- **The table's selection outlived its rows.** Rows hidden by the
  search stayed chosen and were acted on, and a row that left the list
  stayed chosen.
- **Enter sent a message an input method meant to end a composition**
  where the browser reported `isComposing` false with key code 229
  (Safari).
- **No platform operation pauses a bot or starts a paused one.**
  `startBotWorkspace` recovers only a workspace its place stopped for
  `EgressLimit` or `DiskFull`, and the place's Bot interface
  (`bot/api/declaration/v1alpha1/bot.go` in garamsh/garam) has no word
  that pauses, so an endpoint here would write a word nothing acts on.

## Decision

1. **Bots lists every bot the caller may read in one table**: the
   organization's bots on operators, the bots declared on its clusters
   and the bots members registered from their PCs. A row's name is a
   button, the row's one tab stop for its profile, and carries
   `aria-expanded`. A row holds no link into a conversation.
2. **One profile panel, from Bots and from Chat.** The panel
   (`platform-web/src/app/console/_components/bot-profile.tsx`) shows
   the name, the state and where it runs, the sentence saying what
   makes the state so, Runs on for a cluster's bot and Owner for a
   PC's, whose tag says where it runs. Its Chat button leads to
   the conversation and is left out on Chat, which holds it; its
   Settings button leads to a bot's page where it has one. In Chat the
   header's name opens and closes it beside the conversation, and
   another conversation starts with it closed. It is a
   side column from `lg` and the whole screen below it. The page's
   `bot` address opens the bot's profile as it loads, which People's
   links to registered and cluster bots use.
3. **The panel is keyboard-complete.** It takes focus as it opens;
   Escape closes it unless a dialog or a menu over it took the key (they
   prevent its default as they close) or an input method's composition
   has it; focus returns to the name that opened it, found again by its
   bot where the table redrew the cell. The open profile is read from
   the rows now listed, so one whose row left the list closes, and the
   list is keyed by organization so another organization's list starts
   with no selection and no panel.
4. **Where a bot runs is a tag**: "Owner's PC" for a bot registered
   from a member's PC, whose state is the presence its PC reports, and
   "Org cluster" for the others, followed by the cluster's name or
   "Nowhere yet". The PC tag says "Owner's" because the console does
   not run on the caller's PC.
5. **A read that failed is said.** Where the cluster bots or the
   registered bots could not be read, a banner names what is missing
   above the table, which lists the rest, apart for a refusal ("You
   can't view …", info) and a read that was not answered ("Couldn't
   read …", warning). A conversation is offered from a row and the
   profile only where `iam:chat.post` is not denied. Bots has a
   loading boundary in the table's shape.
6. **The table's selection is what is shown.** It acts on the chosen
   rows the search still shows, drops a row that left the list, and
   does not take it back; select-all is indeterminate while only some
   rows are chosen. The shared `DataTable` does this for every table.
7. **Enter sends only outside a composition**: `isComposing` false and
   key code not 229.
8. **People lists cluster bots with the people and the other bots.**
   An operator's bot there keeps its own page; a registered or cluster
   bot opens its profile.
9. **Start and Pause wait for the place.** The table's selection bar
   keeps adding to a group. Start and Pause for the chosen bots, and
   Pause or Resume in the profile, are not built until the place's Bot
   interface carries a pause word and a start that resumes it
   (garamsh/garam#3246); garam-server#138 follows it.
10. **The menu is not changed here.** Folding a space's bots under
    Bots in the menu belongs to the navigation change.

## Rejected alternatives

- **A Start and Pause that call `startBotWorkspace`.** It is answered
  409 for any bot not stopped for `EgressLimit` or `DiskFull`, so the
  buttons would fail for almost every bot.
- **A server endpoint writing a pause word first.** The place does not
  read it and the declaration's schema prunes it: a control with no
  effect.
- **A tag that says "This PC".** The console runs in a browser, on
  no one's PC.
- **A page per bot, as before, for operator bots.** The profile is
  the one place a bot is looked at from Bots and Chat; a bot's own
  page stays where it has settings to change.

## Consequences

- A member sees every bot of the organization in Bots, and a click
  never leaves the table or the conversation.
- `DataTable`'s selection changes for People, Teams and the other
  tables that use it: a chosen row the search hides is no longer acted
  on.
- The web has no bulk Start or Pause until garamsh/garam#3246 is
  released and garam-server#138 is done.
