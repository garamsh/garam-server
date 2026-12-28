# Remote devices

garam carries what a person's devices seal for each other and reads none
of it. What the devices and the relay exchange is
`specs/remote-devices/spec.md` of garam; this document is what
garam-server holds.

## Current decisions

- **The relay serves a person's devices where `GARAM_REMOTE_DEVICES` is
  set, and delivers to a device over one open stream**
  ([ADR-0447](./adr/0447-garam-server-keeps-a-persons-remote-devices-in-tables-of-their-own-and-orders-every-write-by-the-lists-head.md)).
  They are the `remote_*` tables of `platform/migrations/`, which is
  authoritative for their columns and bounds.
- **The setting can name the accounts alone the relay serves.** To any
  other, the routes answer as a path that does not exist and take
  nothing. A leaving is handed in without a session and answers the same
  whoever it names. It does not hide that the server has the feature:
  what is answered without a session is as for any served route.
- A person has one list and one open approval.
- Documents are kept as the bytes that were signed.
- `internal/device` takes a list's entries and a key document where
  garam's `lib/remote` takes them; that library is authoritative for the
  documents and the list's rules.
- Every write of a list's devices locks the list's head row first. The
  sweep holds no list: it takes the rows it can have at once and leaves
  the others, so that it waits for none.
- A write that takes a session's row and rows of its device takes the
  session's first, and envelopes are locked in the order of their key,
  as ending a session does. A sign-out, a revocation and a password
  change or reset that postgres ends to break a deadlock are run again.
- A write that speaks for a device reads again, holding the session, that
  the session is still that device's.
- A list is not begun anew with its own first entry.
- An approval's parts are only carried. `internal/device` writes each
  once, keeps the order an approval by numbers has, and takes none after
  the approval ended. An open one begun again keeps its parts.
- An approval holds the kind of device the listed one says it adds, and
  the relay decides nothing by it. A page takes part by itself only in one
  that adds a browser, and in one that says no kind once the person asks.
- A browser's leaving is handed to the other devices only once it is
  released, which also deletes what waits for the browser and what it
  sent. It stays released. One handed in without a session has its
  signature checked against the listed key before the list is held.
- A removed device likewise loses what waits for it and what it sent.
- An envelope is kept only from its sender, between listed devices that
  did not leave, where its form, times and signature hold. Nothing of it
  goes into an error or a log. Of one that ended already a kept head
  alone is kept. What waits is read in pages.
- What waits is bounded: kept ones per recipient, live ones per sender
  and recipient, and both in bytes per account, hosts' and viewers' kept
  apart. `internal/device` is authoritative for the numbers. What ended
  is dropped, then counted and kept, in one transaction under the list's
  lock.
- The heads of ended kept envelopes are held for 30 days. Past a bound
  on their bytes, of one sending device or of an account, no kept one is
  taken, so that none is deleted early. A removed or left device's are
  deleted with what else it sent.
- `serve api` deletes what has ended, in every process.
- A session is one device's by a claim the device signed, which
  `lib/remote` reads. A session claims one device and no other. The
  newest claim holds, and every session that claimed a device is kept
  (`remote_claims`), so that a removal ends each. A device that left
  claims none. A session is told the device it claimed, so that a page
  without that device's keys says to sign out before it is approved again.
- Erasing an account removes all of it.
- A device has one stream, the newest it opened, whichever process holds
  it. A change to a person's devices is announced by triggers on their
  tables through Postgres `LISTEN`/`NOTIFY`, naming the person alone, and
  each stream reads what changed itself. A process that listens again
  wakes all its streams, and a stream that opens anew is given all that
  waits, so that no announcement has to arrive.
- A stream is ready only after it sent all that waited, a sender's in the
  order of its numbers. The last kept numbers it names, of senders that
  are still there, are read before what waits, and what a change is told
  against before the list is said.
- A live envelope is deleted once a stream wrote it and is still its
  device's. A long send looks between its envelopes for a newer stream
  and the process's stop.
- A keep-alive comes often enough that the console's proxy ends no quiet
  stream.
- After each read and before it writes, a stream asks again whether its
  session may still hear. It ends with the device's removal, the
  session's end or expiry, a newer stream, and the process's stop.
- A process holds a bounded number of streams, of one account and of all;
  `internal/api` is authoritative for the numbers. An announcement waits
  for no stream.
- A phone's notification extension reads with a reader token, which
  its own session opens: one for a phone, kept as a hash, and gone by the
  trigger that forgets a push token. It reads the newest of what waits and
  came with an ask to wake the phone, and no other route takes it. It
  reads only while the phone's session can still be used and its account
  is not closing. `internal/device` is authoritative for its bounds, which
  the database counts, for every process at once. The reads of a minute
  are counted in a fixed window, so twice the bound can fall within one
  minute across two of them. It is bound to no key:
  whoever takes it learns how many sealed envelopes wait, how large and
  when, and between which devices of which account, and opens none.
- Where the switch is off, the routes are not registered, so their paths
  answer as any that does not exist. The routes are those of garam's
  `api/openapi.yaml`, which is authoritative for them.
- A person's browser session, their chat's, or an app's, which is bound
  to a key, reaches them. A CLI session does not.
- A route that speaks for a device takes the device the calling session
  claimed, never one the request names alone. The session of a list's
  first device claims it as the list begins.
- A list is begun, and a device that is no browser claimed, by an app's
  session alone. A browser's device is claimed by a chat session alone,
  which claims no other, so that a script in the console cannot act as
  the browser. An approval is begun by the
  session of a listed device that is no browser.
- A list takes another's place only within the time that counts as a
  fresh sign-in. An app's session is signed in when its person was, which
  it keeps from the code it was opened by (`sessions.authenticated_at`);
  one that keeps no such time counts as signed in long ago.
- A removal and a leaving delete every session that claimed the device,
  and the sign-in each came from, in the same transaction.
- A session that is deleted while it could still be used releases its
  browser's leaving and deletes what waits for the browser and what it
  sent. A trigger on the sessions does so, so that every way a session is
  ended is one. The pruning of a lapsed session is none
  ([ADR-0449](./adr/0449-garam-server-releases-a-browsers-leaving-by-a-trigger-on-the-deletion-of-a-live-session.md)).
- A leaving handed in without a session is limited per client address,
  and per IPv6 network, in each process.
- A phone that holds no stream is woken by a push of one fixed sentence,
  where a host asked for it with an envelope. Its own session gives its
  push token, which goes with its removal and the end of
  that session. A token is one phone's: its newest registration takes it
  from any other. A phone has a push in 30 seconds at most, and what is
  asked meanwhile is sent when they have passed, where it still waits.
  Apple and Google are each off until the deployment configures them
  ([ADR-0450](./adr/0450-garam-server-wakes-a-phone-by-one-push-port-and-keeps-its-token-as-that-phones-sessions.md)).
- An approved browser reaches these routes by a session of kind `chat`
  ([sign-in.md](./sign-in.md)), from the origin apart from the console's
  that `garam chat` serves. Decided and not built: the pages it serves
  ([ADR-0460](./adr/0460-the-chat-with-a-pcs-bots-is-served-by-a-server-of-its-own-and-its-session-is-a-kind-that-only-the-remote-routes-read.md)).
- The page's code for a browser as a device (`chat-web/src/device.ts`)
  makes its keys, none of which a script can export, and keeps what an
  approved browser holds in IndexedDB, under a lock that its tabs share.
  A browser that the list removed, or that left, forgets its keys, and so
  does one another account signs in on, and a sign-out from the page
  deletes every account's.
- A signed-in page is approved by the code it shows or by two numbers
  (`join.ts`, `devices.tsx`), keeps nothing before the person takes the
  device that approves it, and claims its session each time it opens.
  Decided and not built: cards and the renewal of receiving keys.
- The words between an approved browser and the owner's computers
  (`link.ts`, `stream.ts`) go over one stream that one tab holds. What
  is kept of them is the numbers of each computer, its last key
  document, its erases of the last 8 days and the browser's own kept
  words the computer does not have yet (`peers.ts`); no
  conversation is stored, and nothing is stored once the browser's keys
  are gone. A word is counted as taken once what it asked for was done,
  so one a closed page did not finish comes again. A list that does not
  go on from the one taken stops the link, and no key document older
  than the last one taken is sealed to.
- The approved page lists the chats of each computer (`home.tsx`,
  `lists.ts`), held in memory and asked for again on each opening. A
  computer that answers that web access is off has its list dropped; one
  that released the browser keeps it on the screen until the person
  signs out, to be approved anew, and is asked first.
- An open chat (`conversation.tsx`) is put together from its computer's
  pages as the phone's app does it (`pages.ts`, `reading.ts`), in memory
  only, and is named by no address. No card or work is drawn.
- What is written in a chat shows how far it got (`outbox.ts`). A word
  its computer does not have yet is among the link's kept words, so it
  is shown again after the page is opened anew; while its computer or
  garam cannot be reached it says that it waits and can be taken back.
  One its computer received is drawn until it is among the chat's items,
  the chat is opened again or an erase takes it. Words that did not
  arrive and whose chat is listed no longer are kept apart, on the
  screen alone. Signing out, to reconnect or not, first names what was
  not sent and what is still in an input box.

## Rationale

garam decides the channel
([ADR-0447](https://github.com/garamsh/garam/blob/dev/docs/architecture/adr/0447-an-owner-talks-with-the-bots-of-their-pc-from-their-other-devices-through-garam-which-carries-only-what-the-devices-sealed-for-each-other.md),
[ADR-0457](https://github.com/garamsh/garam/blob/dev/docs/architecture/adr/0457-an-approved-browser-talks-with-the-bots-of-the-owners-pc-and-a-bot-without-isolation-is-used-and-known-only-at-its-pc.md)).
One row to lock gives every check of a person's list one order, and a
person's devices are few.

## Open questions

- None.
