# ADR 0402: A batch of questions reads an organization's policies once and is decided several at a time

> Status: accepted
> Date: 2026-12-23

## Context

One read of the inbox asks the policy service some hundreds of
questions, nearly all of one organization's pages. The service decided
a batch one question at a time, and each question read every active
policy of the organization and composed it with the system tier.
ADR-0146 holds that the service keeps no cache, and that one added later
serves no decision older than a write it answered.

## Decision

1. Within one `Evaluations` request, an organization's active policies
   are read once, at the first question that needs them, and composed
   once for each pair of resource and sender organization and each of
   the two principal compositions. Nothing is kept past the request. A
   read that fails is not kept.
2. A batch's questions are read and decided several at a time, under a
   bound all batches share that leaves connections to other calls, and
   answered in the order asked. The first fault of the whole call in
   that order is the one it answers.
3. Entities are read for each question, as before.

A write answered before a request is sent is read by it. One answered
while a batch is being decided may reach some of its answers and not
others. A question asked after it reads the entities the write left and
may still be decided by the policies the batch read before it: old
policies with new entities, for as long as the batch runs.

## Consequences

- A revocation holds from the next request, as before.
- A batch holds several of the service's database connections at once.
- A caller that needs a write reflected asks again after the write is
  answered; a batch already in flight does not promise it.
