# ADR 0242: A release upload sends a large file as multipart and marks each object with its cache lifetime

> Status: accepted
> Date: 2026-12-12

Drafted for #2554, which reserves this number.

## Context

- [ADR-0231](./0231-releases-are-published-on-garam-sh-from-a-release-storage-that-ci-writes-and-the-site-lists.md)
  decision 2 has `tooling/release-publish.sh` refuse a file of 100 MB or
  more, and says the key is write-only, before the store existed.
- The store is up (aurora#1079, `docs/architecture/releases.md` in
  garamsh/aurora). A request through Cloudflare is capped at 100 MB, and
  the S3 client sends a larger file as a multipart upload by default, in
  parts of 8 MB.
- The store sets no `Cache-Control` itself: the uploader sets it on each
  object, and a versioned file served without it is cached by
  Cloudflare's defaults for its extension.
- The release key puts, gets and aborts multipart uploads under `garam/`
  alone and cannot list or delete.

## Decision

Decision 2 of ADR-0231 changes in three places and stands otherwise.

1. The upload refuses no file for its size. The S3 client sends a file
   over the edge's cap as a multipart upload with its default part size,
   and nothing in the script raises that size.
2. Each file under `garam/<version>/` is uploaded with
   `Cache-Control: public, max-age=31536000, immutable`, and
   `garam/index.json` with `Cache-Control: public, max-age=60`. A
   versioned file is still never replaced, which the immutable header
   depends on, and the index is still written last.
3. The key puts under `garam/` and cannot list or delete; it is not
   write-only. The run still reads nothing through it and asks the
   public address what exists.

## Consequences

- A package of any size can be released; a part that fails leaves an
  incomplete upload the store aborts after a day.
- A file uploaded without the header would be cached by default rules, so
  a new upload path carries the same flag.
- A rebuild that puts different bytes under an immutable key may be
  served stale for up to a year, so a rebuilt release purges the zone's
  cache for `dl.garam.sh` (aurora's `releases.md`).

## Signs the decision was wrong

- Cloudflare caches a version's file for less than its header says, or an
  index for longer than a minute.
- A multipart upload through the edge fails for parts of 8 MB.
