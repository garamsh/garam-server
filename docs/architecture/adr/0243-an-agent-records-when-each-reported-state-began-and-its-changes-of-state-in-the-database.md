# ADR 0243: An agent records when each reported state began and its changes of state in the database

> Status: accepted
> Date: 2026-12-12

Drafted for #2206. The numbers 0239 (#2609) and 0241 (#2616) are held by
open pull requests; 0240 is on `dev`.

## Context

- An agent reports two states, provisioning (the operator) and runtime
  (the agent), and the API answered only `updatedAt`, the last report of
  either. The console bot page could not say since when a bot is in its
  state, how long, when setup finished, or what happened lately.
- A state report that repeats the state is common (the agent reports on
  a schedule), so `updatedAt` says nothing about when the state began.

## Decision

1. **The database keeps it, by a trigger on `agents`.** Migration 000102
   adds `provisioning_since` and `runtime_since` to `agents` and an
   `agent_events` table. A `BEFORE INSERT OR UPDATE` trigger sets a
   state's `since` to the report's time only when the state changes, and
   inserts one event row (kind, state, previous state, time) for each
   state that changed. A trigger covers every writer of a state, now and
   later, and a repeated report moves neither.
2. **`Agent` carries `provisioningSince` and `runtimeSince`**, both
   required. For a `ready` agent `provisioningSince` is when its setup
   finished.
3. **`GET /orgs/{org}/agents/{agent}/events`** (`listAgentEvents`)
   answers the latest events, newest first; `limit` defaults to 20 and
   is capped at 100. It needs the action `getAgent` needs
   (`iam:bot.read`), so no new permission exists.
4. **Creating an agent is no event.** The history starts with the first
   change; an agent never reported shows `unknown`/`pending` since its
   creation. Rows existing at the migration take `updated_at` as the
   start of the state they hold, the latest the start can be.
5. **Events are not pruned here.** An agent has few state changes; a
   retention rule is a decision for when the table is large.

## Consequences

- The console shows the since time, the duration, the setup-finished time
  and an Events card from these fields (#2460).
- A bot that flaps writes two rows per flap; the 100 cap bounds a read,
  not the table.
