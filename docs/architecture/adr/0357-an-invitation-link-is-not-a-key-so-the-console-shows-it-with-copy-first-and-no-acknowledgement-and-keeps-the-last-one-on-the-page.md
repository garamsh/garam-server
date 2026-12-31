# ADR 0357: An invitation link is not a key, so the console shows it with Copy first and no acknowledgement, and keeps the last one on the page

> Status: accepted; superseded in part by
> [ADR-0487](./0487-a-member-is-added-on-one-page-which-shows-the-invitation-link-it-made-until-the-page-is-left.md)
> (where the link is shown, closed and kept)
> Date: 2026-12-21

Drafted for garam#3189, the UI and UX review of the console, whose
report (`/var/tmp/garam/uiux-review/report.md`) found the invitation
dialog asking a person to tick "I have stored the invitation link"
before it would close. The PM decided on 2026-12-21 to remove the
acknowledgement and record why. It amends
[ADR-0103](./0103-the-console-has-one-design-system-and-asks-the-server-what-a-caller-may-do.md)
§Patterns in what SecretReveal is used for; SecretReveal itself, and
every key, credential and enrollment token it shows, stand.

## Context

- **The invitation link was shown as a key.** The console handed it to
  SecretReveal, which cannot be dismissed until its secret is copied,
  downloaded or ticked as stored. A person who had just pressed Copy
  still had to press Done, and one who had not was held in the dialog
  by a checkbox.
- **A lost link costs nothing that cannot be made again.** An invitation
  admits one person once and expires
  ([ADR-0006](./0006-invitation-tokens.md)). An administrator sees every
  pending one, revokes any, and makes another in the same dialog
  ([ADR-0136](./0136-a-pending-invitation-is-listed-by-an-id-that-admits-no-one-and-revoking-deletes-it.md)).
  A key lost is a key rotated, a cluster disconnected or a bot
  re-enrolled; a link lost is one more press of Create invitation.
- **garam does not show a link again.** The pending list carries an id
  that admits no one, never the token (ADR-0136), so once the dialog
  closes nothing in the console can bring the link back.

## Decision

1. **The invitation link is not a secret the console reveals once.** It
   is shown in the invitation dialog itself, with the role it admits as,
   Copy as its first button, and no acknowledgement; Escape and a click
   outside close it like any dialog
   (`platform-web/src/app/console/orgs/[org]/members/_components/invite-dialog.tsx`).
2. **Copy closes the dialog.** A copy the clipboard took closes it and
   marks the page's link button Copied for a moment; a copy the browser
   refused says so and leaves the link to be selected by hand.
3. **The page keeps the last link it made.** Since garam does not show
   a link again, the members page holds the last one issued in the
   browser's memory and offers it again on an "Invitation link" button
   beside Invite, until the page is left. Creating another replaces it.
   It is never put in a URL, client storage or a toast, which is
   [web-app.md](../web-app.md)'s rule on where the token may appear.

## Consequences

- Inviting is one press shorter, and a person is never held in a dialog
  by a checkbox for a link they can make again.
- A link closed without copying is still on the page until it is left,
  so a slip costs nothing; after that, the way back is revoking it and
  making another, as before.
- SecretReveal stays the pattern for what garam answers once and costs
  something to lose: a key, a credential, an enrollment token. A new
  secret is judged by that cost, not by whether it is a token.
- Holding the link in page memory is new: before, nothing kept it past
  the dialog. It stays in the tab that made it and goes with that tab.

## Signs the decision was wrong

- An invitation sent to the wrong person is accepted before it is
  revoked, and the report traces the slip to the link being copied or
  kept without a moment to check it.
- Administrators ask for the link of a pending invitation after leaving
  the page, often enough that garam answering it again is wanted: then
  the page's memory is a stopgap for a read the API should offer.
- A link is found in a place the console should never have put it,
  such as a shared screen's history of the page's button.
