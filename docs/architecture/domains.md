# Domains

garam's domains, named by the subject matter each owns, and what else
under `platform/internal/` is not one.

## Contents
- What a domain is here
- The domains
- The shape a domain takes
- Sub-responsibilities in a boundary of their own
- Delivery surfaces
- Shared code below the domains
- Store implementation status
- Open questions
- Future domains

## What a domain is here

A domain is a boundary named for the subject matter it owns and never
for a technical role
([structure.md](./structure.md) §Boundaries and dependency direction).
garam has ten, and each has a responsibility
document of its own named for the subject: the Go package implementing
a domain is named in that document and is not the domain's name
([ADR-0048](./adr/0048-garams-domains-are-named-by-subject-matter.md)).

Three kinds of folder under `platform/internal/` are not domains, and
each has a section of its own below. A **sub-responsibility** belongs to
a domain's subject and is held in a boundary of its own for a reason
recorded there. A **delivery surface** composes several domains, which
is what stops it being one ([structure.md](./structure.md) §The shape).
**Shared code** sits below the domains that need it.

## The domains

Each is a responsibility document of its own, named for its subject;
the Go package implementing it is in parentheses.

- [remote-devices.md](./remote-devices.md) — a person's own devices and
  what they seal for each other (`platform/internal/device`)
- [organizations.md](./organizations.md) — the tenant hierarchy
  (`platform/internal/org`)
- [users.md](./users.md) — human identity (`platform/internal/user`)
  and its deletion (`platform/internal/account`), and the webhooks of a
  person's automations (`platform/internal/webhook`)
- [sign-in.md](./sign-in.md) — how a person proves who they are, and
  the session that carries the proof afterwards
  (`platform/internal/authn`)
- [authz.md](./authz.md) — the rules that decide what a subject may do,
  asked of the policy service (`platform/internal/policydecision`)
- [operators.md](./operators.md) — what an organization records about
  an operator and what it authenticates with
  (`platform/internal/operator`)
- [bots.md](./bots.md) — what garam declares on an instance, what it
  reports back and its bots' tokens (`platform/internal/bot`)
- [apps.md](./apps.md) — apps, their installations in an organization
  and their instances, and what an instance authenticates with
  (`platform/internal/app`); built in part
- [bot-records.md](./bot-records.md) — a bot record an operator
  holds, provisioned outside garam
  (`platform/internal/bot`)
- [machine-identity.md](./machine-identity.md) — who is calling on the
  listener a machine identity authenticates on
  (`platform/internal/machine`)
- [messaging.md](./messaging.md) — the durable queue a message reaches
  a bot through, the consent that lets one cross an organization
  boundary, and the signature on every message garam hands out
  (`platform/internal/message`)
- [agent-email.md](./agent-email.md) — an organization's email domain
  and the email of its bots (`platform/internal/agentemail`); the
  domains built and run by nothing, the rest decided, not built
- [audit.md](./audit.md) — the record garam keeps of what it decided,
  which holds message sends alone (`platform/internal/audit`)

## The shape a domain takes

Each domain's package contains:

- `<domain>.go` — aggregate types and sentinels.
- `store.go` — `Store` interface.
- `service.go` — the `Service` contract, where the domain has
  behaviour to coordinate; a domain that is only types and persistence
  has none.
- `postgres/` — the `Store` implementation against PostgreSQL, in a
  package named for the technology it implements against, which is what
  `docs/convention/stack-go.md` §Service layout requires
  ([ADR-0069](./adr/0069-the-aggregates-are-data-carriers-so-the-driver-leaves-the-domain-package.md)).
  It holds the hand-written `postgres.go`, the domain's hand-written
  `queries.sql`, and the `db/` package sqlc generates from that file and
  never edits by hand. The domain package imports none of it, which is
  the point: `go list -deps` on the domain reports no `jackc/pgx`.
- `*_test.go` — tests.
- `mocks/` — mockery v3 output, generated from the interfaces
  `.mockery.yaml` names.

**All ten have this shape today.**
`platform/internal/user`, `platform/internal/watch`,
`platform/internal/org`, `platform/internal/operator`,
`platform/internal/app`,
`platform/internal/bot`, `platform/internal/bot`,
`platform/internal/message` and `platform/internal/authn` each keep
their store in `platform/internal/<domain>/postgres/` (#1083), and
`platform/internal/machine` persists through
`platform/internal/machine/postgres` and had no driver import to move.
`go list -deps` on a domain package names no `jackc/pgx`.

A store splits into `postgres_<concept>.go` files beside `postgres.go`,
inside the same package, when one Postgres type carries the methods of
more than one aggregate (`org`, `bot`, `authz`) or of more than one
`Store` interface (`operator`, `message`). What splits is a receiver's
methods and not a package's stores: `platform/internal/authn/postgres`
implements five `Store` interfaces on five types, each named for what
it stores (ADR-0069), and keeps them in one `postgres.go`.
`ls platform/internal/*/postgres_*.go` names no package now: `org`'s,
`operator`'s, `bot`'s and `message`'s splits moved with
their stores into `platform/internal/<domain>/postgres/`. A split
stayed under the domain while its aggregates' fields were unexported,
so whatever rehydrated one shared its package — a state the nine have
been passing through rather than a position the project holds.
[ADR-0069](./adr/0069-the-aggregates-are-data-carriers-so-the-driver-leaves-the-domain-package.md) settled the write half on evidence about the surface:
no method on any of these aggregates assigns a field, so the fields are
exported, the store leaves for `platform/internal/<domain>/postgres/`,
and the argument that kept it beside the aggregate ends with the
encapsulation it rested on. It supersedes
[ADR-0066](./adr/0066-no-aggregate-gains-an-exported-restore-path-to-satisfy-a-layout-rule.md),
which had refused that change while a layout rule was the only reason
offered for it. A store beside its aggregate is therefore not a defect
in a domain that has not converted, and is one in a domain that has.

`platform/internal/machine` persists only the evidence of how each
caller authenticated (ADR-0109), and its package holds none of the
storage files above. It is its types, the recheck a lifecycle decision
asks, the listener it builds, and the seams it reads and writes through:
the tokens a caller presents, the registration that admits the caller
(ADR-0070), a certificate for itself, and the recorder that evidence
goes to. The composition root satisfies all of them, so the package
imports neither `platform/internal/bot` nor
`platform/internal/operator` and the domains cooperate through `grn.GRN`
alone. The recorder's store is `platform/internal/machine/postgres`.

`queries.sql` and `db/` are a source and its output, not two copies.
Every generated file says so in its first line, and `make check-gen`
fails on any drift between them. `sqlc.yaml` names where each pair
lives, so a domain that has moved its store is read there rather than
assumed. Every entry reads the whole `platform/migrations/` directory as
its schema, so each domain sees the one schema the database has, and
none keeps a list of the migrations it believes touch its tables. Each
entry also sets `omit_unused_structs`, so its `db/` package holds only
the models its own queries read (#1151).

A change announcement reads no row, so it is not in `queries.sql`, and
`platform/internal/watch` issues both halves from Go.

## Sub-responsibilities in a boundary of their own

Four folders under `platform/internal/` hold a responsibility that
belongs to a domain's subject rather than to one of its own. None is a
domain, and each is a boundary for a reason recorded below —
`structure.md` §Boundaries and dependency direction makes a boundary a
domain, a feature or a bounded context, so being a feature of another
subject and owning a folder are not in tension.

### Watching a bot work

**Both ends of this are unbuilt.** garam's half is built — the stream a
browser reads, the watcher count on the poll, and the fan-out between
the two listeners — and nothing reaches either end of it: no route
under `platform-web/src/app/console/` opens the stream, and nothing
under `platform/internal/delivery/` forwards an event
([adapter.md](./adapter.md) §Watching).
[overview.md](./overview.md) §Out of scope (today) records it.

Who is watching a bot work, and what is carried to them while they
are (ADR-0022). Implemented by `platform/internal/watch`. The subject is
the bot; the boundary is its own because a watch has a lifecycle
neither the bots domain nor the messaging one contains — it begins
when a person opens a bot and ends when they leave, and nothing about
it survives that — and because the two surfaces that need it may not
reach each other at all (ADR-0017).

| Type | Responsibility |
|------|----------------|
| `Event` | one turn event as an adapter forwarded it; garam carries it and never reads it |
| `Subscription` | one open watch: the stream its holder reads, and the lease that has it counted |
| `Service` | opens a watch, carries a forwarded event to the watchers of that bot, and reports how many there are |
| `Store` | the watches that are open |
| `Relay` | the announcement that carries an event to the process holding a stream |
| `Fence` | what the forwarding bot presents to the bot execution fence: the bot, the serial and dates of the token it presented, and its execution token's hash (ADR-0080) |

Nothing accumulates for a bot nobody watches, which is what the
boundary exists to keep true: the service holds an entry per open
subscription and none per bot, the table holds a row per watch, and an
event announced while nobody watches reaches no one and is not kept. A
watcher sees from when it opened, and one that falls behind loses events
rather than holding up the rest — the platform these events come from
drops them for a slow subscriber already (ADR-0013; Sherlock at
[`40ef7acd02d134037132b8179380f54c7286d9a8`](https://github.com/garamsh/sherlock/tree/40ef7acd02d134037132b8179380f54c7286d9a8),
read when the repository was named `gagent`),
so the same answer one hop later is not a new failure mode.

The two ends of a watch are in different processes — a browser opens the
stream on `garam serve api` and an adapter forwards to
`garam serve machine` — and Postgres is the crossing for both the events
and the count (ADR-0027). `Relay` is the event half, as
`LISTEN`/`NOTIFY`: it announces and writes nothing down, so an event
crossing between processes is no more a record than one that never left.
An event too large for one announcement is refused rather than
shortened: a shortened turn would put words in the bot's mouth, where
a refused one is the gap this stream already permits. A bot's
announcement runs the bot's execution fence in the same transaction as
its `NOTIFY`, so a superseded generation announces nothing that commits
after its replacement; one announced before may still arrive after it,
since arrival is not commit order. The fence is the bots domain's
`bot_execution_admit` function, and this boundary imports no package
of that domain (ADR-0080).

`Store` is the count half: a leased row per open watch (ADR-0027).
Postgres measures the lease, so no instance's clock decides when a watch
lapses, and the rows nobody closed are dropped where rows are written.
The holder of a stream carries its lease forward on the same tick it
proves the connection alive on, and a lease it cannot carry forward ends
the stream — a stream nothing forwards to any more shows a working bot
as a quiet one.

Which browser is admitted is decided at the browser-facing listener, by
a grant separate from reading a bot and carried by no role, so a
policy allows `iam:bot.watch` or nobody watches (ADR-0022); whose
events a caller may forward, and whose watchers it may count, is decided
here by one comparison against the identity the caller authenticated as.

### The adapter's delivery loop

Claiming a message for one bot, posting it into that bot's gateway,
and completing the claim the turn that succeeded named (ADR-0018).
Implemented by `platform/internal/delivery`. The subject is message
delivery; the boundary is its own because it runs outside garam, beside
the bot, as a client of the machine listener rather than a part of it
— it imports no domain and no delivery surface, reading that listener's
specification through the models generated from it.

What it must do is [adapter.md](./adapter.md), which is the
responsibility document for it; nothing about the loop is restated
here.

### A token bound to its holder's key

Verifying the DPoP proof (RFC 9449) that binds a token garam issues to
a bot's process to that process's key, and keeping what makes a proof
single-use and a nonce garam's
([ADR-0191](./adr/0191-every-token-garam-issues-to-a-bots-process-is-bound-to-that-processs-key-by-dpop.md)).
Implemented by `platform/internal/dpop`, which persists through
`platform/internal/dpop/postgres`. The subject is who is calling, the
machine identity domain's; the boundary is its own because a proof
and a nonce have a lifecycle no token row contains, minutes long and
over every replica, and because every resource server garam runs
verifies the same proof, while the bot domain only keeps the key's
thumbprint beside its token. It imports no domain and no delivery
surface.

What it does is [machine-identity.md](./machine-identity.md) §A
declared bot's token, which is the responsibility document for it;
nothing about it is restated here.

## Delivery surfaces

Three folders under `platform/internal/` compose several boundaries,
which is what stops each being one ([structure.md](./structure.md) §The
shape). They are named here as what they are; what each serves and what
admits a caller to it is [api-surface.md](./api-surface.md).

- `platform/internal/api` — the browser-facing listener's handlers,
  implementing the ServerInterface generated from
  garam's `api/openapi.yaml` (ADR-0004). It composes the organizations,
  users, sign-in, bots, operators and messaging domains and the watch
  boundary.
- `platform/internal/machineapi` — the machine listener's handlers,
  implementing the ServerInterface generated from
  garam's `api/machine.yaml` (ADR-0019). It composes the bots,
  operators, messaging and machine-identity domains and the watch
  boundary.
- `platform/internal/cli` — the cobra commands and the composition root
  behind them. It is what satisfies every seam a domain declares — the
  `Tokens` and `ServerCertificate` the machine-identity domain reads,
  and the `Groups` the machine listener reads org membership through.

A surface parses what a path names, hands the caller over to the domain
that decides, and renders the answer — turning an `errorx` kind into a
status at its own boundary. What an operator may reach and whose queue
a caller may act on are none of its decisions.

The two listeners reach their domains differently, and what each holds
shows it. The machine listener holds `Service` contracts and exactly
one store — the consent relation's, which is the messaging domain's own
data reached the way the queue is. The browser-facing one holds domain
stores directly, beside the two seams it declares, which it asks the
policy service through.

Neither listener imports the other and they never run in one process
(ADR-0017). Neither imports the policy service: each holds a client of
its own. Neither imports `platform/internal/ca` either, and
`garam serve api` reads no key-encryption key.

Two decisions live at a surface rather than in a domain, because each is
a question about the caller rather than about the subject. Whom a
machine caller may send to is decided at the machine listener: for a
recipient of the caller's own organization the answer comes from the
policy service, which reads the sender's memberships itself (ADR-0168).
A recipient of another organization that is not a bot is refused
before the service is asked; one that is a bot is asked of the
service, which holds the boundary between organizations (ADR-0168). A
post the service does not allow is not rejected — the refusal returns to
the sender as an ordinary inbound message (ADR-0013), written under the
intended recipient's identity because garam holds none of its own
(ADR-0024).

A claim and a renewal answer with how many streams garam is holding for
the bot, because garam cannot dial an adapter and the poll it already
holds is the direction that exists (ADR-0022). The field is always
answered: zero is the ordinary answer, and a shape that changed with it
would make the bot nobody watches the exceptional one. A count that
cannot be read answers zero and is logged rather than returned — the
live view may not cost a message one of its delivery attempts, which is
the same reason ADR-0022 keeps watching off the subscription completion
rests on. A poll that found nothing carries no count: there is no turn
to forward the events of, and the answer is an empty success rather than
a kind, so a caller loops on it rather than telling an error apart.

## Shared code below the domains

A concern three or more boundaries share is extracted below them
([structure.md](./structure.md) §When a new boundary is earned). The
middle column below is a count of domains, and #783 records that
column being counted four times and answering with four different
numbers for want of saying what it counts, so the rule is here:

- **Only a domain counts.** The ten entries above are the whole
  list. A delivery surface, a sub-responsibility held in a boundary of
  its own and another shared package import these packages too, and
  none of those importers is a domain.
- **A domain's generated subpackages are not its code.**
  `platform/internal/<domain>/db/` and
  `platform/internal/<domain>/mocks/` are generator output, which
  `docs/convention/README.md` §Scope places outside what the project
  writes, so an import only one of them carries is not the domain's. Any
  other subpackage is inside the folder the boundary names and is that
  domain, counted once with the rest.
- **A test import is not an import here.** A test import is not a
  dependency of the domain's code, and counting one is what once made
  `platform/internal/keyfile` look like two domains. `go list`'s
  `.Imports` holds what is not a test and `.TestImports` holds the rest,
  so the query below is already scoped to it.

The query names every importer of one shared package; the rules above
say which of those importers the column counts.

```
pkg=github.com/garamsh/garam/internal/pgxerr
go list -f '{{$i:=.ImportPath}}{{range .Imports}}{{if eq . "'"$pkg"'"}}{{$i}}{{end}}{{end}}' ./... |
  sed -n 's|.*/garam/||p' | sort
```

| Package | Domains importing it | Standing |
|---|---|---|
| `lib/errorx` | 9 — every domain | earns its place |
| `lib/grn` | 9 — every domain | earns its place |
| `platform/internal/pgxerr` | 9 — `org` `user` `authz` `bot` `operator` `authn` `message` `audit` `machine` | earns its place |
| `platform/internal/pgxtype` | 9 — `org` `user` `authz` `bot` `operator` `authn` `message` `audit` `machine` | earns its place |
| `platform/internal/pglisten` | 3 — `bot` `document` `presence`, and `watch`, which is not one | earns its place |
| `platform/internal/listfilter` | 5 — `org` `bot` `audit` `authz` `user` | earns its place; ADR-0052 placed it before the count did |
| `platform/internal/wire` | 1 — `authz` | permitted by the wire-format carve-out, not by the count |
| `platform/internal/keyfile` | 1 — `message` | under the threshold; belongs with the domain that owns it |
| `platform/internal/health` | 0 | under the threshold; belongs with the surfaces that mount it |

`lib/grn` holds the `GRN` value type with `New`, `Parse`,
`Validate`, `String` and `IsZero`, and `Org`, the GRN of an
organization, which ADR-0001 makes root-owned (#1150). It depends on
`errorx` only.

`lib/errorx` holds the `Kind` enum aligned with gRPC
status codes, the `Error` interface, and `New` / `Wrap` / `IsKind` /
`KindOf`. It has no dependency of its own.

Both sit under `lib/` since a second module needed them (ADR-0125,
ADR-0132), and the platform's packages import them there
directly (#1708).

`platform/internal/pgxerr` maps a postgres driver error to an `errorx`
error by reading the sql state the driver carries, or, where it carries
none, whether the driver lost its connection (#1165), and labels it with
the operation the caller names rather than with a store's name. It is a
package of its own rather than part of `errorx` because `errorx` is
transport-agnostic by design, so the same errors flow over any surface,
and a pgx dependency there would end that. Which sqlstate becomes which
kind is the package's own doc comment; it is code, and a copy here would
be a second thing to keep true. Every postgres-backed store answers
through it, which is eight domains: the three that each held their own
copy — `org`, `user`, `bot` — `operator`, which never had
one, the sign-in and messaging domains, whose stores read the driver's
error inline until they were routed through it too, and audit and
machine identity, whose stores have answered through it from the start.
The watch boundary's store answers through it as well and is not a
domain, which is why the query above names nine importers where the
column counts eight.

`platform/internal/pgxtype` holds the timestamptz conversion the stores
bind and scan: `Timestamptz` makes a present value of a `time.Time`, and
`Time` reads one back as stored, nil where it is NULL. It also holds
`Contains`, the `ILIKE` pattern a search binds, in which `%`, `_` and
the backslash match only themselves. Every postgres-backed store binds
through it, which is the same eight domains and the watch boundary
`platform/internal/pgxerr` counts; each had declared its own copy
(#1150). It is a wire format and chooses no behaviour, so it is a
package of its own rather than part of `pgxerr`, which is errors.

`platform/internal/listfilter` holds `Filter`, a limit and the
`Cursor` a store reads after, where a limit of 0 means no limit;
`ParsePage`, which builds a `Page` from a request's `pageSize` and
`pageToken` and refuses a token it never issued; and `Cut`, which trims
the extra row a store reads and makes the next token (ADR-0329). It also holds `Needle`, the text `searchOrg` matches names by, and
`ParseNeedle`, which refuses a blank or overlong one (#1583). It depends
on `errorx` only.

Five domains page or search with it, which the count places below
them as it places `errorx`, `grn` and `pgxerr`. It sat below the
domains before the count reached three, because paging is the subject
matter of no domain that pages with it, and a concern is owned by the
boundary whose subject it is rather than by the one it was extracted
from
([ADR-0052](./adr/0052-a-concern-is-owned-by-the-boundary-whose-subject-matter-it-is.md)).
`111bdd55a1bd1225d73ea0415e995ee31a6564b5` (#402) extracted the type
out of `platform/internal/org`, where it was `org.ListFilter`, when the
bots domain gained pagination; that is where it was born and, under
the decision above, not what owns it.

`platform/internal/wire` holds the conversions onto the wire formats the
request surfaces share: the statement `Effect` and a policy's status
with their authz-proto mappings, a statement rendered onto the authz
contract, `errorx` kinds rendered as HTTP statuses and as gRPC codes and
read back from them, and a gRPC error read back as an `errorx` error.
Each listener still holds the gRPC client behind its own `Evaluator`
seam; what the two clients share is these conversions and nothing that
chooses a behaviour. One domain imports it, so the threshold is not what
places it; the carve-out is. Its whole exported surface is a wire type
and conversions in both directions, and nothing in it chooses a
behaviour, which is what the carve-out names.

`platform/internal/keyfile` holds the one rule key material is read
under (ADR-0015): a file only the reading process's owner can reach —
owner-only permission bits and an owner equal to the process's UID, both
read from the open descriptor so no window sits between the check and
the read. `Pair` is a certificate and its key held as the two paths they
arrive at rather than as what they held at startup, so every read
answers with the files as they are now and a replaced pair is presented
on the next handshake without a restart (ADR-0040). The key goes through
the rule above on every read; the certificate beside it is public. It
depends on `errorx` only. One domain reads it, the messaging domain's
`platform/internal/message/transit`, for the OpenBao token on every call
(ADR-0104), which the Cowork's root key shares (ADR-0379);
`platform/internal/ca` reads the key-encryption key through
it, and the composition root reads the machine listener's pair through
it.

`platform/internal/ca` holds the sealer the key-encryption key opens
(ADR-0016): the message signing keys are sealed through it unless a
transit provider holds them (ADR-0104), and in development the
Cowork's space keys (ADR-0379). It signs nothing, and garam
holds no certificate authority of its own (ADR-0118). The rows of
`certificate_authorities` an earlier release wrote are dropped with
the table (ADR-0121), so no sealed authority key is kept. The
composition root and `platform/internal/seal` import
`platform/internal/ca`.

`platform/internal/seal` seals and opens what is kept under an
organization's space keys (ADR-0379), for the base and for the Cowork
alike ([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)).
`platform/internal/seal/postgres` holds the space keys'
rows and the passes over sealed rows. The base's sealed columns are
listed there, and the Cowork's part is handed to the passes by
`platform/internal/document/postgres`.

`platform/internal/orgservice` is the base's switch of a service for an
organization (ADR-0467 decision 14), which the API asks before every
operation of Cowork. It also declares what the base reads a service by,
one interface a service that the composition root passes in by the
service's name (ADR-0467 decision 3). Its parts so far are the previews
of links and whether a part of a page a task is made from is there,
which `platform/internal/document/postgres` answers for the Cowork.
Its others are what an event of the Inbox says as its row is
shown, and the events themselves: a service writes one in the
transaction of its change, and the base's taker, run by `serve api`,
makes the row, once a number
([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
decision 13,
[ADR-0495](./adr/0495-a-mention-in-a-pages-body-is-asked-about-as-the-inbox-takes-it-and-a-share-tells-those-named-alone.md)).

`platform/internal/task` is the base's tasks (ADR-0467). It names the
sealed columns of their tables, which have no plaintext form. Decided,
not built: nothing keeps or reads a task in them yet
([ADR-0467](./adr/0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
decisions 4 to 8,
[ADR-0470](./adr/0470-a-task-keeps-a-row-for-each-change-that-says-who-made-it-when-and-to-which-parts-and-no-word-of-it.md)).

**Each table has one owner**, the base or the Cowork, which
`platform/internal/document` and the packages under it are (ADR-0467).
`platform/tests/integration/table_owners_list_test.go` names the owner
of every table, and the test beside it fails for a table with none, for
a query that names a table of the other side, and for a package of the
base that imports the Cowork.
The places that did so before the line was drawn stand with their
reasons in `table_exceptions_test.go`, a list that only gets shorter.
What a task's errand read and was let have is Cowork's, under the task's
ID, and no foreign key names its parent: triggers of Cowork's, on its
tables and on `tasks` and `task_errand_questions`, delete and refuse what
a key would
([ADR-0492](./adr/0492-the-errands-read-and-let-rows-lose-their-two-foreign-keys-with-the-tasks-errands-and-triggers-hold-what-the-keys-held.md)).

`platform/internal/health` holds what liveness and readiness mean and
the two probes every serve command mounts (ADR-0021). No domain imports
it; the composition root does.

## Store implementation status

| Domain | Interface | postgres | memory | other |
|--------|-----------|----------|--------|-------|
| org | yes (`store.go`) | yes (`postgres/postgres.go` + `postgres/postgres_<concept>.go`) | not planned | — |
| user | yes (`store.go`) | yes (`postgres/postgres.go`) | not planned | — |
| authn.SessionStore | yes (`session_store.go`) | yes (`postgres/postgres.go`) | not planned | — |
| authn.OAuthStateStore | yes (`oauth_state_store.go`) | yes (`postgres/postgres.go`) | not planned | — |
| authn.PasswordCredentialStore | yes (`password_credential_store.go`) | yes (`postgres/postgres.go`) | not planned | — |
| authn.PasswordAttemptStore | yes (`password_attempt_store.go`) | yes (`postgres/postgres.go`) | not planned | — |
| authn.DeviceStore | yes (`device.go`) | yes (`postgres/postgres.go`) | not planned | — |
| authz (policies) | yes (`store.go`) | yes (`postgres/postgres.go` + `postgres/postgres_<concept>.go`) | not planned | — |
| operator | yes (`store.go`, `token_store.go`, `grant_store.go`, `authority_store.go`) | yes (`postgres/postgres.go` + `postgres/postgres_<concept>.go`) | not planned | — |
| bot | yes (`store.go`) | yes (`postgres/postgres.go` + `postgres/postgres_<concept>.go`) | not planned | — |
| ca | yes (`store.go`) | yes (`postgres/postgres.go`) | not planned | — |
| message | yes (`store.go`, `consent_store.go`, `signing_key_store.go`) | yes (`postgres/postgres.go` + `postgres/postgres_<concept>.go`) | not planned | — |
| watch | yes (`store.go`) | yes (`postgres/postgres.go`) | not planned | — |
| audit | no — the writer takes the caller's transaction (ADR-0106) | yes (`postgres/postgres.go`) | not planned | — |
| botrun | yes (`botrun.go`) | yes (`postgres/postgres.go`) | not planned | — |
| botswitch | yes (`botswitch.go`) | yes (`postgres/postgres.go`) | not planned | — |
| orgservice | yes (`orgservice.go`) | yes (`postgres/postgres.go`) | not planned | — |
| machine.Recorder | yes (`recorder.go`) | yes (`postgres/postgres.go`) | not planned | — |

The rows are keyed by the Go package, because a store is named for the
package that declares its interface rather than for the subject above
it.

The postgres implementations are written by hand against sqlc output,
which sqlc generates from each domain's `queries.sql`; the schema
source is `platform/migrations/`. A converted domain keeps both under
`platform/internal/<domain>/postgres/` and an unconverted one keeps them
at `platform/internal/<domain>/`, and `sqlc.yaml` is where each pair's
path is declared. Domain stores go straight to Postgres — no domain
`memory.go` files are planned.

sqlc rather than an ORM, re-examined and unchanged: it parses the real
schema and the real query at build time, so a renamed column fails the
build instead of a request. `platform/migrations/` stays the one schema
source, where an ORM's auto-migrate would make a second. The
storage-agnostic goal is delivered by the `Store` interface, which an
ORM's tags and associations would reach past. And the features already
in use — `LISTEN`/`NOTIFY`, triggers, and the row-level locking a queue
needs — are where an ORM hands the work back anyway. See
[`../plans/roadmap.md`](../plans/roadmap.md).

## Open questions

- **Whether the organizations domain holds one responsibility or
  several.** `#608` counts six concepts in `platform/internal/org` —
  `Organization`, `Group`, `Project`, `Membership`, `Invitation` and
  `Role` — each with its own `postgres_<concept>.go`, and the
  browser-facing surface split the same way. Naming the domain settles
  what its subject is and not how many subjects there are; nothing
  recorded here divides it, and until something does, this binds
  nothing.
- **What owns a concern once it is extracted below the domains.**
  [structure.md](./structure.md) §Open questions holds this, and
  `platform/internal/keyfile` and `platform/internal/health` are the two
  packages waiting on it: each is under the threshold that would place
  it below the domains, and no decision here says which boundary should
  own it instead.
  [ADR-0052](./adr/0052-a-concern-is-owned-by-the-boundary-whose-subject-matter-it-is.md)
  decides what owning is and not what holds a concern once it is
  extracted, so it gives these two the test to be read against rather
  than an answer.

## Future domains

| Domain | Location (planned) | Responsibility |
|--------|---------------------|----------------|
| workflow | `internal/workflow` | workflow definition and execution |
| doc | `internal/doc` | permissioned document |
| token | `internal/token` | API token exchange (browser sessions live in `platform/internal/authn`) |
| secret | `internal/secret` | a reference to a secret an external store holds — never the value (ADR-0036) |
