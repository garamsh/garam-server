# ADR 0197: garam reads a bot's Available condition from its place's report, ages it by its own clock, and answers it with a watch

> Status: accepted; superseded in part by ADR-0411 (decision 6's
> resource, where a bot is the caller)
> Date: 2026-11-29

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

Drafted for #2129, the pair of garam-bot ADR 0046 decisions 4 to 6 and
of interface 4's REP-10 and REP-11 as pinned by `platform/go.mod`
(`garam-bot/api v0.0.0-20261124091800-c64ffab99e81`). It stands beside
[ADR-0188](./0188-garam-keeps-a-connected-clusters-latest-report-as-untrusted-display-data-and-its-last-contact-from-its-token.md)
decision 3, which has garam read no `status` and is not edited.

## Context

A sender needs to know whether a bot can take a message before it
sends one. The bot's place knows whether the bot runs, and says so as
one condition, `Available`, on the Bot object it reports (interface 1
STA-2). garam keeps that report as display data and reads none of it
(ADR-0188 decision 3), and a place that has gone silent reports
nothing, so a place's own words cannot say that it stopped.

REP-10 and REP-11 name what garam may read and how it ages the answer:
the one condition of a Bot object it declared,
`connector.contactInterval` for how often the place promises a
request, and garam's own clock for every deadline. A place's
`observedAt` and `lastTransitionTime` are its own clock and are never
compared with garam's.

The route is the first that asks a policy question about a bot as the
resource. The `Bot` entity in `policy/schema/iam.cedarschema` is
`@caller("none")`, so the policy service is never fed a bot as a
principal, and `iam:bot.read` can be decided only on the organization.

Alternatives weighed:

- **Judge at read time only, with nothing stored.** It holds no
  version for a watcher to name, and it cannot tell a change from a
  repeat, which a long poll needs.
- **Judge only when a report or a request arrives.** A place that went
  silent sends neither, so its bot would stay `True` for ever.
- **Take the place's `status` for `since`.** It is the place's clock.

## Decision

1. **garam reads one condition and one interval of a report.** It
   reads the condition `Available` of a Bot object it declared
   (`owner: garam`, the marker naming the declaration), with its
   `status`, `reason` and `observedGeneration`, and
   `connector.contactInterval`. Every other member stays display data
   as ADR-0188 decision 3 has it, and the condition as the place wrote
   it, `message` included, is answered as display data beside the
   judgement.
2. **The judgement is the first that holds, by garam's clock alone:**
   - `Unknown` `PlaceUnreachable` where the instance's last contact is
     older than its contact interval plus 60 seconds. The interval is
     300 seconds where the report sends none or one outside 30 to 300.
   - `Unknown` `ReportStale` where the latest report arrived more than
     360 seconds ago.
   - `Unknown` `NotReported` where there is no report, or it holds no
     condition for the bot.
   - the reported condition otherwise.
3. **A reported value outside the enumeration is not trusted.** A
   `reason` STA-2 does not name is answered `Unrecognized` with the
   reported `status` kept, so a newer place's reason still moves a
   sender on its status. A `status` that is not `True`, `False` or
   `Unknown` is answered `Unknown` `Unrecognized`. `since` is garam's
   time of the last change of `status` or `reason`, and a judgement
   that repeats leaves it and the version alone.
4. **garam judges on each report, on each read, and every 30
   seconds.** A report judges the instance's bots as it is kept, a
   read judges the bot it answers before answering, and a sweep judges
   every instance holding a live Bot declaration, so a deadline passing
   with nothing received is answered within 30 seconds of it, and an
   answer is true whether or not a sweep has run. The judgement is kept
   in `bot_availability` (migration 000094), one row per declaration,
   written only where status or reason changed. The place's last
   contact stays the app system's (ADR-0193), read when judging, and
   no hook fires on each contact: a contact that revives a place is
   seen by the next read or sweep, not at that request.
5. **One route reads it, as a long poll over a version cursor.**
   `getBotAvailability` takes `after`, a version, and `wait`, from 0 to
   50 seconds. A request whose `after` is not the current version is
   answered the current state at once, one whose `after` is current is
   held until the version moves or the wait ends, and one without
   `after` is a read. Each change is announced on the Postgres channel
   `garam_bot_availability` and woken in every replica holding a
   watcher. A bot is read at most 300 times a minute, which is
   five a second against a held poll's one.
6. **A person under `iam:bot.read` on the organization and an agent of
   it read; every other caller is told there is no such bot.** The
   browser route is `/orgs/{org}/bots/{bot}/availability` and the
   machine route `/bots/{bot}/availability`. The machine route admits
   an agent of the bot's own organization whom the policy service
   permits `iam:bot.read` on that organization. A bot of another
   organization, one declared nowhere, a tombstoned one and a caller
   the policy denies are each answered 404, and the policy is not asked
   about another organization's bot, so none of them is learnable by
   asking. A bot as caller is not admitted until the policy service
   decides one: that needs the `Bot` entity fed as `@caller`, which is
   #2137.

## Consequences

- A sender can read whether a bot can take a message, and the answer
  ages by garam's clock where the place cannot.
- `serve api` and `serve machine` gain `getBotAvailability`, the
  migration adds `bot_availability` and its version sequence, and
  `serve machine` runs the 30 second sweep.
- `iam:bot.read` is a new action, granted to the owner, the
  administrator and the member, and one an agent's policy may grant
  (`platform/internal/org/role.go`, `policy/schema/iam.cedarschema`).
- garam now reads `status` of one condition of a report. ADR-0188
  decision 3 stands for every other member.
- The owner's ask that other bots see availability is not met until
  #2137: until then a bot cannot read the answer.
- A place that returns after silence is answered `PlaceUnreachable`
  until the next read or sweep, at most 30 seconds.

## Signs the decision was wrong

- A sender sends to a bot answered `True` that its place no longer
  runs: the place stopped reporting inside the 360 seconds of
  `ReportStale`, or stayed in contact with a stale report.
- A watcher is answered later than the change by more than a second,
  which means the channel's wake is not reaching it and the recheck is
  carrying the poll.
- A later interface reads a second condition of a Bot, or of another
  kind, so that one condition and one interval are no longer the whole
  of what garam reads.
- #2137 finds the `Bot` entity cannot be fed as `@caller` without
  deciding every question on the organization again.
