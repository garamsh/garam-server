# Users

Human identity. Implemented by `platform/internal/user`, whose
PostgreSQL store is `platform/internal/user/postgres`.

**The `Policies` field is built in part.** A user's directly assigned
policies are stored and carried on the aggregate, and nothing collects
them into a decision: a policy reaches a subject as the policy service
holds it, not through this list.

`User`'s fields are exported and it has no accessors: every one of them
is a value the store writes and reads back, and the aggregate holds no
invariant over any of them
([ADR-0069](./adr/0069-the-aggregates-are-data-carriers-so-the-driver-leaves-the-domain-package.md),
superseding ADR-0051's accessor for this aggregate). `user.New`
remains, because it stamps `CreatedAt` and `UpdatedAt` from one instant
rather than copying what it was passed.

| Field | Meaning |
|-------|---------|
| `GRN` | user identifier (`service_type = "user"`): `usr-` and 32 hex digits drawn at random (`user.NewGRN`), so it says nothing of the person or of how they sign in. An account made before garam ADR-0421 keeps the one it had |
| `Nickname` | display name, not enforced unique |
| `Roles` | directly assigned roles |
| `Policies` | directly assigned policies |
| `CreatedAt`, `UpdatedAt` | insert and last-update instants |

How a user signs in is not a field of `User`: `user_sign_ins` leads from
each way to sign in to the user, with the hash of the address that way
verified, and goes with them
([sign-in.md](./sign-in.md) §Which account a sign-in leads to).

## Photo

A person's photo is not a field of `User`: `platform/internal/photo`
keeps which object of the file store is whose, in `user_photos`
([ADR-0457](./adr/0457-a-persons-photo-is-drawn-again-by-the-server-and-read-by-those-who-share-an-organization.md)).
The server draws every upload again at 512 pixels and seals it under a
key of its own, the address changes with each picture, and the person
and the active members of an organization they are in read it.

`setMyPhoto`, `deleteMyPhoto` and `getPhoto` serve it, and its path is
carried by `me`, `updateMe`, `setMyPhoto` and each member of an
organization. `setMyPhoto` takes a picture only where
`GARAM_PHOTO_UPLOADS` is set, which `me` answers. A replaced, removed or
erased account's object is deleted at once, and `serve api` tries again
every hour what was not. An object no row names, after a restore or a
migration taken back, goes with `garam cowork files sweep`. Without a file store the three routes answer
503 and nobody has a photo.

## Deleting an account

garam ADR-0420 decides what a person's deletion of their account does.
It reaches past the user row, so it is a package of its own,
`platform/internal/account`, whose store changes the rows of the other
domains in one transaction; the user row keeps when it was asked for,
when it is due and when erasing began (`user.Deletion`). An account is
erased `user.DeletionWait`, seven days, after it was asked for, and is
cut off from the moment it is. The date is stored at the request, so
one a person was told stands when the wait is changed.

- **Asking.** `PUT /v1/me/deletion` takes a browser session, or a
  device session of a client registered `inApp`, which is the phone
  app's ([ADR-0461](./adr/0461-the-phone-apps-session-asks-for-the-deletion-of-its-account.md)).
  Its sign-in is at most `user.FreshSignIn`, ten minutes, old: the
  sign-in a web client's session was opened from, or the one a device
  session keeps through every refresh, read from the database. An older
  one is refused `sign_in_again`. Where `GARAM_ACCOUNT_DELETION` is not
  true the request is refused 403; the rest of this section does not
  depend on it.
- **The one active owner of an organization is refused** `last_owner`
  with the organizations named, and nothing changes. A suspended owner
  is not an active one.
- **What the request does**, all or nothing: it suspends the person's
  active memberships and marks them `suspended_by_deletion`; ends
  their sessions, approved devices and preview sessions, the
  credentials of the bots they registered and what their PCs said of
  presence; removes the app connections they made; and records
  `deletion_requested` ([audit.md](./audit.md)). Once it stands, the
  apps' providers are asked to revoke, for five seconds at most, and the
  policy service is waited for. Neither takes the request back. Apple is
  asked in the same seconds where the person signed in with it to ask.
  Where they signed in another way and the account has Apple's, the
  answer of `GET` says `appleByHand`: they end garam's access in the
  settings of their Apple Account.
- **While it lasts** the person may sign in, and the session does three
  things: read the deletion, take it back and sign out. Everything else
  answers 403 `account_closing` ([sign-in.md](./sign-in.md) §An account
  being deleted), and the site's `/login` shows the three.
- **Taking it back**, `DELETE /v1/me/deletion`, ends the suspensions the
  request made, known by their mark, and none an administrator made
  before it or since. App connections and ended sign-ins do not come
  back, and it ends the sessions and approvals of devices, but the
  session it is called with, and the credentials of the person's bots
  once more, so that none that was under way at the request outlives it.
  Once erasing has begun it is refused 409 `account_erasing`.
- **A connection being renewed** is locked while its provider is asked,
  for 15 seconds at most. The request waits half a second for it, lets
  go of everything it holds and begins again, so the person's
  organizations are not held up meanwhile.
- **What is open already ends** within a minute: a watch of a bot, a
  live page and a preview's WebSocket ask again whether the sign-in
  they were opened with stands.
- **Nobody joins meanwhile.** Making an organization, an invitation or a
  membership, and connecting an app, hold the user row open
  (`userpg.HoldOpen`), so of one of them and a request at the same time
  the later sees the earlier. Locks are taken in one order: the
  organizations by GRN, then the user.

### Erasing it

Every `serve api` looks once a minute for accounts past their date
(`account.Erasing`, `platform/internal/cli/account.go`), and one process
at a time erases an account, under an advisory lock of its connection.
Each step does nothing where it was done before, so a process that
stops, or a try that is over its five minutes, leaves an account the
next look goes on with. The gauge `garam_account_deletions_stuck` counts
the accounts an hour or more past their date in the database, -1 where
they cannot be counted.

1. **Every organization is looked at first.** Where the person is the
   one active owner of any, nothing is erased: one line is logged that
   names the organizations, and it is tried again an hour later. Until
   then the person may still keep the account. Otherwise
   `deletion_started_at` is written, from where nothing takes it back.
2. **The chats with bots go**, by the person's GRN and so in an
   organization they left too, and each bot is told to forget them, as
   when a person deletes a chat.
3. **The person leaves each organization** the way a removed member
   does, so their registered bots, seats, places in teams and projects
   and the sharing with them end as they do there.
4. **Every service is asked to erase the person** and their registered
   bots (`orgservice.Erasure`; `platform/internal/cli/erasing.go` lists
   the services). `service_erasures` holds when each was asked and when
   it was done, and one that says done is not asked again. A try is over
   in a minute and one that fails is logged. Until each has said done the
   user row stands and the next look asks again. Half an hour past the
   date nothing is asked any more.
5. **One transaction erases the rest**, the user row last, and leaves
   one record, `deleted`. A service that has not said done half an hour
   after the date has its declaration run here by the base
   (`EraseDeclared`), which `service_erasures.declared` records. Each
   declaration of a person runs here once more also where the service
   said done, for what was written since
   ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
   decision 15). A program that finds a row of a service it does not
   know erases nothing.

Cowork's declaration is `platform/internal/document/postgres/erase.go`,
and is also all its own step does. The rows others hold in their Inbox
of the person's copies of pages are told gone by the event it writes.

What stays is the organization's: pages, comments, messages between
people, orders and the records of who did what. They name the person by
GRN alone, which says nothing of who they were and is given to nobody
again. An invitation the person made still stands.

A database restored from a backup is told what was asked for, taken back
and erased since, and which organizations were deleted, by
`garam account-deletion restore`
([deployment-needs.md](./deployment-needs.md) §Restoring a backup).

`tests/integration/account_columns_test.go` lists what erasing does with
every column that can hold a person, words or bytes, and a test fails
for a column in none of its lists.

## Webhooks of a person's automations

An automation is on the person's PC, and garam knows its identifier
alone. A webhook is an address outside garam that is to start one
(garam ADR-0428, `platform/internal/webhook`).

- **A webhook is its bot's record's.** `webhooks` names a row of
  `personal_bots`, whose owner is the webhook's, and goes with it, so
  with the person. A person has 10, and an automation one, which may
  change its bot.
- **An address holds 128 random bits**, the row's `id` in hex, under
  the console's `/api`. No log, trace or error holds it: a trace of any
  path that may hold one names the route instead (`nameWebhookPaths`).
  The console, which hands the request on, logs the route alone too
  (`platform-web/src/lib/proxy-log.ts`).
- **The secret and what a request says are sealed** under the person's
  own space key, with the information string `seal.Webhooks`, bound to
  the person, the webhook, the column, the row and the key's version.
  Where the key cannot be had nothing is kept. The resealing knows both
  tables and leaves them sealed when the pages are unsealed.
- **A request is kept once for each signature**, for as long as its
  secret stands: `webhook_requests` keeps the signature when what was
  sent is deleted, which is when the PC has it or after 7 days. At most
  20 wait at a webhook, and 100 of a person's are kept in 24 hours. A
  new secret deletes them all, and one that was checked against the
  secret before is not kept. What a new secret or a deletion takes goes
  out of the day's 100 as well, which the person alone can bring about.
- **A request that does not open is emptied** when its PC asks for it,
  and the next one is answered. Where the key cannot be had it stays.
- **A request is taken on its signature alone**, `X-Hub-Signature-256`
  over the bytes of the body, under the secret as the person was given
  it. One client, an IPv6 /64 being one, sends 3,000 a minute, and 120
  to one webhook, and an IPv6 /48 sends 30,000, counted by each process
  before anything is read. A request past one of them is counted under
  none, so one loud webhook spends nothing of an address many people's
  are sent from; a body has at most 256 KiB,
  of which the first 32 KiB are kept as text. No such webhook, no right
  signature, a bot that is switched off, an account whose deletion was
  asked for and a secret that does not open have one answer, 404, the
  same to the letter; the last is counted by
  `garam_webhook_secrets_unopened_total`. A signed `ping` is answered
  and not kept.
- **Only the person's own session reaches the rest**
  (`platform/internal/api/webhook.go`), and a secret is in the answer
  that made it alone. The lists choose by the PC in the bot's record. The
  report a PC sends of its bots is answered with whether a request waits
  for one of them; garam opens no connection to the PC and wakes no bot.
- `serve api` forgets each hour what is 7 days old.

## Memberships, names and settings

A user can belong to multiple orgs; membership is recorded only in the
organizations domain (`Membership` / `org_members`), never duplicated on
the user. Roles on the user are direct grants, collected by the api
server alongside group- and project-derived grants at check time
([authz.md](./authz.md)).

A signed-in user changes their own nickname with `PATCH /v1/me`. The
route names no user: the session does, so a person cannot change
another's. The nickname is trimmed and must keep one to 100
characters of UTF-8 text (`user.ParseNickname`) that holds nothing
nobody sees: a control, zero-width or direction character is refused
here and in the name of a bot, a team and a project
(`platform/internal/naming`, ADR-0394 decision 6). The
write is a row no outbox trigger watches, so it raises no feed mark.

A person's own settings are kept on the user row, in `preferences`, so
they follow the person to any computer. `GET /v1/me/preferences` reads them
and `PATCH /v1/me/preferences` changes the fields it names; both name no
user, the session does. A key the stored document lacks reads as its
default, which for the notifications is on: chats, hand-offs and bot
faults each raise a desktop notification until the person turns that
kind off. A fourth, `email`, says the person wants what notifies them
sent to their address as well; it is off until they turn it on
([ADR-0280](./adr/0280-an-agent-reports-its-own-presence-under-its-execution-fence-and-a-member-sets-their-notifications-from-the-web.md)), and
nothing sends the mail yet, so no app offers it (#2862). Like the nickname, the write is one no outbox trigger watches.

`preferences.language` is the language of the apps' words: `en`, `ko`
or `system`, the default, which follows the computer's own. The route
refuses any other value (`user.ParseLanguage`); a `PATCH` that leaves
it out leaves it.

`preferences.cowork` is the person's own Cowork menu of each
organization: the order of its top folders, which are folded and which
hidden, and their favorites, as lists of page IDs
([ADR-0429](./adr/0429-the-order-folding-hiding-and-favorites-of-a-persons-cowork-menu-are-their-preferences-and-a-move-says-what-it-would-change-before-it-is-made.md)).
The API names an organization by slug and the row by GRN, and answers
and takes only those the person is a member of. A patch replaces each
list it names and no other, in the one statement that writes the row. A
list holds 500 IDs, favorites 100, and no ID is checked against what the
person may read. While a person has no favorites for an organization, a
client shows the organization's pins.
A membership that ends takes that organization's menu off the row, in the
same transaction, and the menus of all a person's organizations together
are bounded at 256 KiB (`users_cowork_menus_size`); a patch past that is
refused as a whole.
