# ADR 0449: A browser's leaving is released by a trigger on the deletion of a live session

> Status: accepted
> Date: 2026-12-27

## Context

ADR-0447 decision 5 had the write that signs a browser out release its
leaving, and never a trigger, because a session that only ran out is
deleted too and is no sign-out. A session is ended by several writes in
several domains: a sign-out, a revocation, a password change or reset, an
account closing, and whatever is added next.

## Decision

This supersedes the second and third sentences of ADR-0447 decision 5.
It also changes decision 1's "No other table changes" and decision 5's
first sentence: `sessions` holds when an app's session was signed in
(`authenticated_at`), and every session that claimed a device is kept in
`remote_claims`.

A trigger on the deletion of a row of `sessions` releases the leaving of
the browser the session claimed and deletes what waits for it and what it
sent. It fires only for a session that could still be used, by its access
token or its refresh token, so the pruning of a lapsed one is no
sign-out.

## Consequences

- A write that ends sessions does so without knowing of remote devices.
- Ending a session takes rows of the devices' tables, so a write that
  holds one of those rows takes the session's first. What ends sessions
  is run again where postgres ends it to break a deadlock.

## Signs the decision was wrong

- A live session is deleted by something that is no sign-out.
- Deadlocks between a sign-out and a device's write are seen.
