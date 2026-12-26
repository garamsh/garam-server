# ADR 0429: The order, folding, hiding and favorites of a person's Cowork menu are their preferences, and a move says what it would change before it is made

> Status: accepted
> Date: 2026-12-26

garam ADR-0439 decides the menu; this is garam-server's part. Its
decision 10 kept favorites out of a person's preferences and sauce has
since put them in, which its errata record.

## Context

- `users.preferences` is one jsonb document per person, read and
  written by `GET` and `PATCH /v1/me/preferences`; the write merges
  keys.
- A pin (`cowork_pins`, 20 at most) is the organization's: one
  person's press shows it to everyone. Released clients read and write
  pins.
- A move answers only after it is made. A request body's unknown
  fields are ignored.

## Decision

1. **Preferences take `cowork`, keyed by organization.** Each entry is
   `{order, collapsed, hidden, favorites}`, lists of page IDs and no
   name. A patch replaces each list it names, whole, for each
   organization it names; the rest stays. The API keys it by slug and
   the column by organization GRN. A list holds at most 500 IDs
   (favorites 100). A session alone reads or writes it, only for an
   organization the person is a member of. No migration.
2. **An ID is not checked against what the person may read.** A client
   passes over an ID it has no page for, so the list tells nothing.
3. **Favorites are each person's.** While a person has no `favorites`
   for an organization, a client shows the organization's pins; the
   first change writes the whole list, and from then on it is theirs.
   The console and the desktop's organization Cowork read this one
   list. The pin operations and `cowork_pins` stay for released
   clients and are deprecated.
4. **A move can be asked about, by its own operation.**
   `previewCoworkPageMove` takes what a move takes. It runs the move's
   own function, checks and refusals included, in a transaction it
   rolls back, and answers whether who may reach the page would change,
   naming no page the person may not read, with a `stamp` of that
   change. Nothing the move writes outside that transaction, such as an
   event or a call to another service, is written while asking, and no
   event, version or audit entry is left.
5. **A confirmed move is made only if the answer still holds.** A move
   takes `confirmed: <stamp>`; where the change it would now make has
   another stamp it is refused with 409 `cowork.move_changed` and the
   client asks again. A move without it is made as today, so released
   clients keep working. No new client moves without asking first; where
   the server answers the question with 404, it says that it cannot tell
   whether access changes and moves only once the person confirms.
6. **A move puts no folder into a place that holds none.** A folder does
   not go under a file page or the skills' page (400 `cowork.folder`),
   nor under the bots' memory, which takes no member's page at all.

## Rejected alternatives

- **A table of menu rows.** The document is small, read whole and goes
  with the account.
- **Turning pins into favorites by migration.** It writes every
  member's document, and released clients would go on writing pins.
- **A `preview` field on the move.** A server put back to an earlier
  release ignores it and makes the move; it answers 404 to an operation
  it does not know and does nothing.
- **A preview with its own check.** Two judgements drift.
- **Favorites on the device.** The web and the desktop would differ.

## Consequences

- A pin made by a released client after a person first changed their
  favorites does not reach that person's list.
- Two screens changing the same list at once keep the later write.
- A preview costs what a move costs.
- A server put back to an earlier release keeps `cowork` in the column
  (the write merges keys) but does not answer it, and answers 404 to
  the preview.
- A released client that reads preferences and changes another field
  leaves `cowork` as it was, and a change for one organization leaves
  another's lists.

## Signs the decision was wrong

- Members ask for a favorite the whole organization sees.
- `move_changed` is met in ordinary use.
- A preview's answer differs from what the move then does.
