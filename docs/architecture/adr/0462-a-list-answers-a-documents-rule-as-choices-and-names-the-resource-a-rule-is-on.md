# ADR 0462: A list answers a document's rule as choices, and names the resource a rule is on

> Status: accepted
> Date: 2026-12-28

This amends decision 1 of
[ADR-0456](./0456-the-policy-service-renames-and-stops-a-stored-policy-and-answers-several-actions-at-once.md)
and nothing else in it.

## Context

- garam's screen of rules shows who each rule is for, what it allows and
  on what. A check gives one rule's choices (ADR-0427), at 60 checks a
  minute.
- Most rules of an organization are documents' access policies: a share,
  who may list a page, what bots alone may reach, what is open to all.
  A list carries no body of one, so the screen could not tell which
  document a rule is on.
- A rule with an `unless` is no choices, and its head still names its
  resource.
- A list of 200 document rules took the policy service about 2.5 ms of
  CPU, and reading each rule's text on each list about 27 ms.

## Decision

1. **`ListPolicies` asked for bodies, and `GetPolicy`, answer a
   guardrail or a permit's default version as `choices`** where
   ADR-0427 reads it so. A role link has none.
2. **A list answers a document's access policy its `choices` and still
   no body.** Every other policy's body and choices are added first, as
   one, and a document's choices after them, within the 3 MiB a list
   holds. A policy left out has neither, which a caller reads as
   unknown.
3. **Both answer `resource`, the GRN the default version's head names by
   `resource ==` or `resource in`**, as Cedar read the head. It is empty
   where the head names none, names one by its type or names the whole
   organization. A list answers it whether or not the body has room. It
   says nothing of what a condition narrows or excepts, and gives no
   right to read the resource.
4. **No title is answered.** A title is sealed, and a reader of the
   rules may not be a reader of the document.
5. **What a text says is kept in memory under the organization and the
   text itself**, up to 16 MiB of text, past which all are dropped. A
   version is read once per process, and no write has to put a kept
   reading right.

## Consequences

Measured on one machine, release build, one list of document rules,
half shares and half `unless` guardrails:

| rules | CPU before | CPU read on each list | CPU kept | first list, kept |
| ----- | ---------- | --------------------- | -------- | ---------------- |
| 200   | 2.5 ms     | 23 to 30 ms           | 2 ms     | 40 ms            |
| 1000  | 4 ms       | 160 to 260 ms         | 2.5 ms   | 100 ms           |

- The first list after a start reads every text on the request's
  thread.
- Each replica keeps its own readings.
- A service that predates this answers neither field, and a platform
  that predates it reads neither.

## Signs the decision was wrong

- Organizations hold more than 16 MiB of rule text, so lists read every
  text again.
- The first list after a start is slow enough to be noticed.

## Options considered

- **Keep a reading under the policy and its version.** A policy deleted
  and created again under one identifier would be answered with the old
  text's reading.
- **Store a reading with each version.** It changes what the store holds
  and has to be filled for the versions already written.
- **Read the resource from the choices.** A rule with an `unless` has
  none.
