# ADR 0428: A person's place on a page goes to its readers over the live stream and is kept nowhere

> Status: proposed
> Date: 2026-12-26

## Context

People who have one page open see each other's edits and not where the
others are (ADR-0338). The screen draws each other person's cursor with
their name. A place changes several times a second, means nothing a
moment later, and names a person, so who may send one, who is sent it
and what holds it are decided here.

## Decision

1. **Only a person who may edit the page sends a place.**
   `putCoworkCursor`, on a node's `live`, asks `iam:document.write` on
   the node at every call and takes a person's own session alone: a
   bot's credential, a delegated token and an errand are refused.
2. **A sender says where, never who.** The body is an id the editor
   made for this open screen, a UUID, and the place as a Yjs relative
   position of 200 bytes at most, or no place, which takes the cursor
   away. The server gives the name and the colour from the signed-in
   person: the name as a comment or a task names them, and the colour as
   a number from 0 to 5 worked out from their GRN.
3. **A place is sent as a `cursor` event of `streamCoworkLive`**, to
   the streams of people's own sessions that may read the node. A bot's
   stream and a delegated token's are sent none.
4. **A stream that may no longer read is closed before it is sent
   anything more.** Before writing any event a stream asks what its
   keep-alive asks, whether the caller is still accepted and may still
   read the node, and holds the answer for one second at most.
5. **A place crosses the `serve api` processes as an update is
   announced**, over `garam_live_update`. It has no table, so the
   announcement carries it: the node in the clear, for a process nobody
   follows the node in to leave it, and the rest sealed under the
   node's name (as ADR-0423 seals a suggestion).
6. **No row, no audit event and no log line holds a place.**
7. **Five a second from one connection, twenty from one person.** A
   process refuses what is past either with 429, and hands its streams
   no more than five a second of one connection. A follower whose buffer
   is half full loses places before it loses updates.
8. **A place lapses.** A screen drops a cursor 30 seconds after the
   last it heard of it. An editor sends its place when it moves, again
   every 10 seconds while its window has the focus, and no place when
   the window loses the focus or the page closes.

## Consequences

- A screen that has just opened shows another's cursor at that
  person's next send, within 10 seconds.
- The bound on what a process accepts is per replica, as ADR-0178's
  are, so two replicas accept up to twice it. What reaches a reader
  stays at five a second per connection.
- An app without the event passes over it, as `streamCoworkLive` says
  of a name it does not know. A server without the route answers 404,
  and the editor stops sending. Nothing else differs on either side.
- While a release rolls out, a process of the older release that is
  announced a place logs that it read no update.

## Rejected alternatives

- **Yjs awareness.** Its state is what each client writes of itself,
  the name among it, and it is carried between clients by a relay that
  does not read it.
- **A table of places.** Every process would read it instead of being
  told, and it would keep where a person was in backups.
- **A WebSocket.** It would carry both directions in one connection,
  beside a stream and a request that already carry an edit.

## Signs the decision was wrong

- A person reports a cursor that stays after its owner left.
- Announced places delay announced updates.
