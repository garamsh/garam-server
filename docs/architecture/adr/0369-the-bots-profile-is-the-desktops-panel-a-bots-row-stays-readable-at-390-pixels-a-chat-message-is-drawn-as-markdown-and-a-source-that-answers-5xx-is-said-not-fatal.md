# ADR 0369: The bot's profile is the desktop's panel, a Bots row stays readable at 390 pixels, a Chat message is drawn as Markdown, and a source that answers 5xx is said and not fatal

> Status: accepted
> Date: 2026-12-21

This amends
[ADR-0365](./0365-the-console-opens-a-bots-profile-from-bots-and-from-the-chat-header-and-bots-lists-every-bot-with-where-it-runs-while-start-and-pause-wait-for-the-place.md)
in decisions 2, 4 and 5, after the first review of Chat and Bots on
the web against the desktop (score 5 of 10 for the web) found four
defects that made the web unusable or untrue where the desktop is not.

## Context

- **At 390 pixels Bots showed only the name column.** The state, the
  place and the last report sat in columns a phone has no room for,
  and a row said nothing of where its bot runs.
- **Chat printed Markdown as typed.** A bot's reply with `**done**` or
  a list showed its marks, where the desktop draws it.
- **A 5xx from one source killed the page.** `refusableRead` told a
  refusal and an unreachable service from a read that answered, but
  threw on a 500, so Bots, which lists three sources, showed an error
  page instead of the rows of the other two.
- **The profile panel was a card.** It was a 320 by 343 box that
  covered a column of the table when it opened, unlike the desktop's
  full-height side panel.

## Decision

1. **A source that answers 5xx is not answered.** `refusableRead` and
   so `orgRead` return `unreachable` for a `GaramApiError` with a
   status of 500 or more, as they already did for a lost connection or
   a 503. The banner of decision 5 of ADR-0365 ("Couldn't read …",
   warning) therefore stands for every state a read can fail in, and
   the table lists the sources that answered.
2. **The panel is the desktop's.** From `xl` it is a column 360 pixels
   wide that takes its width from the page, so the table is not
   covered, with a left border and no shadow; below `xl`, and on a
   phone over the whole width, it is fixed over the page with a shadow.
   Its header is "Profile" and a Close button (44 pixels on a phone),
   its avatar is 72 pixels and drawn from the bot's name, and under
   the name come the state, the place tag and the sentence saying what
   makes the state so. Chat and Settings are buttons below that, and
   Owner is the one row, since the tag already says where it runs.
   Escape closes it unless the key came from a field or an input
   method's composition.
3. **A place tag is one chip**: "Owner's PC", or "Org cluster · name"
   for a cluster's bot, written on one line.
4. **A Bots row is readable at 390 pixels.** Below `sm` the Status and
   Runs on columns are left out and the name cell carries a second
   line with the state's dot and word and the place tag. The Last
   report column and the sentence under the state are no longer in the
   table: the panel holds the sentence. A row's name button and
   actions button are 44 pixels tall on a phone.
5. **A Chat message is drawn as Markdown** by `components/markdown.tsx`,
   which the console already used. HTML in a body is shown as the text
   it is, and only `http`, `https` and `mailto` links become links, so
   a body cannot put markup or a script link on the page.

## Rejected alternatives

- **Catching 5xx in each page.** Every page reading through `orgRead`
  would repeat it, and a page that forgot would die as Bots did.
- **A separate phone table.** Two tables to keep alike; hiding columns
  by breakpoint keeps one.
- **A sanitizer run over HTML in a message.** The renderer builds
  elements from tokens and never takes markup, so there is nothing to
  sanitize afterwards.

## Consequences

- A 5xx from a source reads as "Couldn't read …" where the console
  once showed an error page; a caller cannot tell a 500 from an
  unreachable service, which they cannot act on differently.
- The web's Bots no longer shows when a bot last reported; the desktop
  shows it in the profile.
- The remaining differences of the review (the selection bar, the
  time of a message, the words of the table's checkboxes and the
  button colours) stay as they were and are left to a later change.
