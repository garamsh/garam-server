# ADR 0329: Every list of the browser API pages by pageSize and an opaque pageToken naming its last entry's sort value and id

> Status: accepted
> Date: 2026-12-16

Drafted for #2957. The decision is sauce's on #2957 (2026-12-16), the
issue body being the spec. It builds on
[ADR-0327](./0327-the-browser-api-is-served-under-v1-answers-a-refusal-as-an-rfc-9457-problem-and-keeps-a-deprecated-path-answering-ninety-days.md):
an invalid token is refused as an RFC 9457 problem.

## Contents
- Context
- Decision
- What this does not decide
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

The lists of `platform/api/openapi.yaml` paged five ways: `limit` with
`offset`; `before`, `beforeId` and `limit`; `before` alone; an `after`
or `before` written where the list put it; and `pageSize` with
`pageToken` for `listAuditRecords` alone. Each client carried a pager
for each, and an offset skipped or repeated an entry whenever a row was
added or removed between two reads. The first release fixes what
callers send, so the scheme is chosen before it.

## Decision

1. **Every paged list of the browser API takes `pageSize` and
   `pageToken` and answers `nextPageToken`,** the names
   `listAuditRecords` already used. `offset`, `limit`, `beforeId`, and
   `before` or `after` as paging are removed, with no alias, because
   garam has published no release. `availabilityAfter` filters by time
   and stays.
2. **A list keeps its order.** The newest-first lists (chat, events,
   mail, credential, send and change events, invitations, agent events,
   access logs, room messages) stay newest first; the lists by GRN or
   by name stay so.
3. **A token is opaque and names the last entry of its page**: the
   value the list is ordered by and the entry's id, as base64url of a
   JSON pair (`platform/internal/listfilter`). The store reads the rows
   after that pair in the list's order, so entries that share an
   ordering value are neither skipped nor repeated between pages. A
   token that does not decode, or names a value the list cannot hold,
   is a 400 problem of kind `invalid_argument`.
4. **`pageSize` is bounded by the list.** Absent or 0, it is the
   bound; above it, the bound; negative, 400. The bound is 100 unless
   the list names its own: 50 for chat and room messages and for
   `listPermissionHolders`' candidates, 200 for a Cowork drawer's
   nodes. A list never answers whole in one read.
5. **A page without `nextPageToken` is the last.** A list filtered
   after the read (ADR-0172) cuts its token from the last row read,
   not the last answered, so a short page, or an empty one, can carry
   a token and a client follows it.

## What this does not decide

- The machine listener's lists (`platform/api/machine.yaml`, such as
  the default cluster's instances), which #2957 does not name.
- Lists that answer whole, such as an organization's members or
  operators: they take no paging parameter now and gain none here.
- `searchOrg`'s `limit`, which bounds results per kind and pages
  nothing.

## Rejected alternatives

- **Keeping `offset` for the lists ordered by GRN.** One scheme is the
  point of #2957, and an offset still drifts when an entry is added.
- **A signed or encrypted token.** The token names a value the caller
  could read anyway; the store checks every read against the policy,
  so a forged token reads nothing the caller may not.

## Consequences

- `lib/platform-sdk-go`, `lib/platform-sdk-ts`, `garam-cli`,
  `platform-web` and `garam-desktop` follow `nextPageToken`;
  `lib/platform-sdk-ts` gains `garamFetchEveryPage` for a screen that
  needs a whole list.
- A caller that read a whole list in one request before now reads it
  page by page, because a default size is the bound and no longer "no
  limit".
- The integration suite walks each list across entries that share one
  instant and checks the walk equals one read of the whole.

## Signs the decision was wrong

- A list whose order is not a column, such as a score, cannot name its
  last entry by a value and an id.
- Clients keep a pager of their own beside `nextPageToken` for one list.
