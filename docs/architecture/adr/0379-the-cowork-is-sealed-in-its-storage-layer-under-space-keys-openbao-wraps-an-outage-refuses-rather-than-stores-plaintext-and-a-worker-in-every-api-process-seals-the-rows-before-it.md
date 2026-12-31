# ADR 0379: The Cowork is sealed in its storage layer under space keys OpenBao wraps, an outage refuses rather than stores plaintext, and a worker in every api process seals the rows before it

> Status: accepted; builds ADR-0356 decisions 7 and 11; supersedes
> [ADR-0152](./0152-garam-may-log-in-to-openbao-with-a-workload-identity-file-beside-the-token-file.md)
> in part (decision 11 below), and
> [ADR-0178](./0178-every-workload-runs-two-replicas-spread-across-nodes-and-the-database-stays-the-coordinator.md)
> in part (its item 5 and version-skew rule, for one upgrade; decision
> 12 below); superseded in part by
> [ADR-0385](./0385-a-cowork-file-is-sealed-in-pieces-under-a-key-of-its-own-in-an-s3-store-its-room-is-reserved-before-it-is-sent-and-the-files-in-the-database-move-one-at-a-time.md)
> (decisions 3 and 6, for a file's bytes); decision 9 amended by
> [ADR-0479](./0479-a-companys-data-is-one-sealed-file-made-from-a-list-that-names-every-table-and-garams-staff-read-by-routes-of-their-own-that-refuse-without-an-owners-grant.md)
> (`unseal` is refused where garam's staff can be allowed to read)
> Date: 2026-12-22

Drafted by the worker building S4 of the Cowork pages plan. ADR-0356
decision 7 says what is sealed and under which keys, and decision 11
says the rows written before it are sealed by a release in Go. They
leave open which code seals, what a value is bound to exactly, what a
request meets while the root key cannot be reached, how several servers
seal the old rows at once, when an old key may be deleted, and what an
operator does by hand.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **One package reads and writes the tables.** Every statement on a
  `cowork_` table that holds text is in
  `platform/internal/document/postgres`. Migration 000175 put a sealed
  column beside each plaintext one, and a `key_version` on each row.
  000185 added a version's name, a change's note and what the change
  took, and the Yjs states a fold keeps (ADR-0380), each as one `bytea`
  column on a row with a `key_version`.
- **garam already speaks to Transit.**
  `platform/internal/message/transit` signs messages with one Transit
  key (ADR-0104), over a token file or a login of its own (ADR-0152). A
  deployment without it uses the key file `GARAM_CA_KEY_FILE`.
- **OpenBao can be away for minutes.** It restarts sealed until it is
  unsealed, and its token file is written by another process. A page is
  opened on every request.
- **Several `serve api` processes run** (ADR-0178), with no leader, and
  one may stop at any statement.

## Decision

1. **The storage layer seals and opens, and nothing above it knows.**
   `platform/internal/document/seal` holds the cryptography and knows no
   table. Beside the store's statements, `sealed.go` names each sealed
   column once and is where a request seals and opens; `resealing.go` is
   the worker's half. No function a request reaches writes a content
   column in plaintext, so a new writer has nothing to forget.
2. **A value is bound to the owner, the page, the column, the row and
   the key version.** Each is in AES-256-GCM's additional data, the
   first four with their lengths, so two different places never read the
   same. The row is the version, the revision, or the ID of a comment, a
   message, a run, a wake or a change. A space key is wrapped together
   with its owner and version, so a wrapped key copied onto another
   owner's row does not open either.
3. **The columns of 000185 hold their sealed values themselves**, and
   plaintext only at key version 0. A second column for the same bytes
   would only have to be dropped again. A row has one key version, so
   naming a version seals all of its row again. **A file's media type is
   sealed as well**, since it is read off the file's name. Decision 7 of
   ADR-0356 does not list it. **A row counts towards its page's bytes
   what it stores**: a sealed value sealed, and any other in plaintext.
4. **A space key is made by the first write or by the sealing's next
   pass**, within a minute, and not in the request that makes the
   organization. That request then does not wait for OpenBao, and an
   organization that never opens the Cowork costs one call.
5. **While the root key cannot be reached, nothing is written in
   plaintext and no answer is wrong.**
   - A key already opened stays in the process's memory for its life,
     so the pages of every space in use go on being read and written.
   - Anything that needs a key the process has not opened answers 503,
     and the transaction it was in is rolled back.
   - After a call fails, one call in five seconds asks the root key
     again and the others are refused at once.
   - Requests that need one key at once share one call for it, and none
     is made while a transaction is open: one that turns out to need a
     key not opened yet is rolled back, the key is fetched, and it runs
     again. A hanging OpenBao so holds no database connection and no
     row.
   - A due wake waits for its key, and is not deleted while the key does
     not open, whatever the reason: settings that name the wrong root key
     are put right, and a deleted wake is not. Its owner's wakes are gone
     past, and hold back no other's.
   - `serve api` starts without reaching the root key, and does not
     start where none is named.
6. **Every `serve api` process seals, once a minute.** A pass makes the
   missing space keys, seals the rows at key version 0, seals again the
   rows under an older version, and deletes a version left without rows.
   Rows are taken a hundred in a transaction, four for files, and
   skipped where another process holds them. A row's key version is the
   only record of progress, so a process that stops leaves nothing to
   repair. A row that does not open is logged by table and ID and left.
   - **A pass goes past an owner whose own key does not open**, with the
     owner's GRN and the kind of error in the log, and `garam cowork
     status` lists that key. OpenBao answers 400 for it. Where the root
     key itself cannot be used, which a call to wrap tells, the pass
     stops and the next one begins again.
   - A batch takes every row it will need when it begins and none that
     another session holds, so it never waits with rows in hand. It
     therefore needs neither the organization's lock nor the order,
     from the top down, in which everything that locks several pages
     takes them (ADR-0373, ADR-0380), and cannot be part of a deadlock
     with one. The unsealing takes rows the same way, and goes over them
     again for the ones it passed.
   - An older version is not looked for while it only waits to be
     deleted, nor for ten minutes after a look that could move none of
     its rows: finding them reads whole tables.
7. **An old space key is deleted once no row has been under it for ten
   minutes**, counted again while the key's row is locked. A writer
   holds that row shared until it commits, so a key is never deleted
   under a write that used it.
8. **What is left is reported in three places**: the gauge
   `garam_cowork_unsealed_rows` by table, a log line while any row is
   left and once when none is, and `garam cowork status`.
9. **An operator has four commands**, on the settings `serve api` has:
   `garam cowork status`; `rotate`, for every space or one; `rewrap`,
   after the root key was rotated in OpenBao; and `unseal`, which takes
   the sealing's lock alone, writes every row back in plaintext and
   fails while one is left. Migration 000186's way down refuses while a
   row is sealed.
10. **The chart takes a Transit key and no other root**, and does not
    render without one. A key file is for development and tests, and has
    a setting of its own, `GARAM_COWORK_DEV_KEY_FILE`, so that a
    deployment that forgot the Transit settings is refused at start
    rather than sealed under the message keys' file. Both together are
    refused too.
11. **In a cluster garam logs in to OpenBao with its pod's identity**,
    over the login ADR-0152 built. A cluster whose OpenBao runs no agent
    beside a pod has nothing to write a token file.
    - The chart projects a token of the pod's service account, for the
      audience the OpenBao role binds and for an hour. The kubelet
      renews it in place, and garam reads it at each login. This is the
      default for `serve api`. `tokenFile` stays for a deployment that
      writes one, and exactly one of the two is taken.
    - `GARAM_TRANSIT_NAMESPACE` names an OpenBao namespace, sent as
      `X-Vault-Namespace` with every login, renewal and Transit call.
    - **The identity file may be read by its group and owned by root.**
      A kubelet writes the token 0640 to the pod's fsGroup, and leaves
      it root's where the pod's containers run as several users
      (kubernetes v1.34.0, `pkg/volume/projected/projected.go` and
      `pkg/volume/util/util.go`, `FsUserFrom`). A file its group can
      write or any other user can reach is refused as before, and every
      other key file stays its owner's alone.
    - `serve machine` takes the same settings, off until named.

    This supersedes ADR-0152 where it holds the identity file to the
    owner-only rule and where it has the chart render the token file
    alone.
12. **A server from before the sealing never runs beside one that
    seals.** The upgrade to this release stops every older api pod before
    it starts a new one, a short outage: `api.recreate` in the chart. So
    does going back, with the unsealing in between. ADR-0178 has every
    Deployment roll and each release readable by the one before it; this
    one upgrade is outside both.
    - Rolling it was considered, with the database refusing what the
      older server writes. That holds back plaintext and not the rest:
      its moves, trashings and restores add empty versions and miscount
      the page, it deletes sealed wakes without waking anyone, and
      PostgreSQL logs the beginning of a refused title. Triggers for
      each of those would outlive their one use.
    - Each sealed table has a check: past key version 0 the plaintext
      columns are empty and the sealed ones are not, and 000185's
      columns begin as a sealed value of that version does. A trigger
      refuses a live state whose revision moves without its sealed
      state. These stay for a server started by mistake.
    - `GARAM_COWORK_SEALING`, `api.coworkSealing` in the chart, turns
      the pass on. The chart leaves it off until a deployment sets it, as
      the last step, once no older server is left
      ([deployment-needs.md](../deployment-needs.md) §Cowork root key): a
      deployment that forgets the line keeps its old rows readable by
      the release before, and the gauge says it is not finished.

## Rejected alternatives

- **Sealing in the domain or the HTTP layer.** A room's fold, a wake
  and an export each read the tables by their own path, and each would
  be a place to forget.
- **Calling Transit for every value.** One view opens a thousand pages.
- **Writing plaintext during an outage and sealing it later.** Backups
  and the write-ahead log would keep what was written, and an outage is
  when nobody looks.
- **A leader, or a migration job, for the old rows.** Transit is not
  reachable from the migration, and a leader is a second thing to fail
  where row locks already divide the work.
- **An init container that copies the identity to an owner-only file.**
  The copy is not renewed, so a login after its first hour fails.
- **An agent beside the pod to write a token file.** It is a second
  process to run and to renew, for a login garam already has.
- **Rolling the upgrade, with a trigger for each write of the older
  server.** See decision 12.
- **Forgetting opened keys after a time.** It narrows what a memory
  dump holds little, since a space in use is opened again at once, and
  turns each OpenBao restart into an outage of the Cowork.

## Consequences

- `serve api` needs OpenBao, which only `serve machine` could use
  before. Its token reaches the Cowork key alone
  ([deployment-needs.md](../deployment-needs.md) §Cowork root key).
- Measured on 5,005 pages of 2 KB in one organization, sealed against
  the same rows in plaintext: a list of 100 pages takes 4.1 ms against
  3.6, a view over 1,000 takes 22.5 against 18.4, and a search that
  reads all of them 101 against 54.
- A page's size counts what sealing adds: 33 bytes a value.
- **What this does not hide.** Someone who reads the database still sees
  the tree's shape, who wrote and when, and how large each value is.
- **What this does not stop.** A row at key version 0 is read without
  being authenticated, so someone who can write to the database can
  forge a page by writing one. Nor is a sealed value bound to when it
  was written, so an older value of the same place and key version, put
  back, opens. A migration in the release after this one refuses key
  version 0, once every row is sealed; that ends the first and not the
  second.
- An organization's wrapped keys go with it, but stay in the database's
  backups until those expire, and open there with the root key.
- **Older plaintext outlives the sealing** in dead tuples, the
  write-ahead log and backups, until they are vacuumed or expire.
- The mail that wakes a bot names the page by its ID alone, since the
  mail is kept in plaintext (`registered_bot_mail`). Mail the releases
  up to `v0.1.0-dev.35` sent names the page's title and path, and
  nothing deletes it.
- Losing the root key loses every page. No copy of a space key exists
  outside its wrapped form.

## Signs the decision was wrong

- The gauge does not reach zero within a day of the release, or a
  "does not open" line is logged.
- Requests answer 503 for the Cowork while OpenBao serves others.
- A search over an organization's pages takes over a second: opening
  the pages, and not reading them, is then what to change.
- A statement on a content column appears outside
  `platform/internal/document/postgres`.
