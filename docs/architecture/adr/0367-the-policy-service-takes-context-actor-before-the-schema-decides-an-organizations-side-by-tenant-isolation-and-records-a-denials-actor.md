# ADR 0367: The policy service takes `context.actor` before the schema, decides an organization's side by tenant isolation, and records a denial's actor

> Status: accepted; amends ADR-0362
> Date: 2026-12-21

Drafted by the worker building the policy service's side of
[ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
decision 6 (S6 of the bot identity standard's plan). The input is the
shape garam's `specs/sandbox-capabilities` 1.0.0-rc.5 fixes: a node
sends `context.actor`, `{"type": "bot", "id": "<act.sub>",
"properties": {"iss": "<act.iss>"}}`, built from the outermost `act`
of the caller's token, with `properties` left out where that `act`
names no `iss`, and the subject unchanged.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **ADR-0362 decides what, not where.** Decision 6 asks the action on
  the resource with the owner and with the bot and denies where either
  does, keeps `context.actor` out of Cedar's context, gives an
  organization what lies inside it, and denies an organization with no
  actor. Its consequences add that the schema admits `Iam::Org` as a
  principal.
- **The schema refuses a context key it does not declare.** The engine
  validates every request against the schema, and no action declares
  `actor`.
- **The manifests are garam's catalogue.** `make -C policy check-gen`
  fails unless the catalogue garam's `lib/grn` pins is what the
  manifests generate, and the catalogue lists the principal types of
  every action. Admitting `Iam::Org` to every action is a change to
  garam's `lib/grn` first.
- **An organization reaches nothing through Cedar.** Tenant isolation
  forbids a principal outside `resource.org.members`, which no `Org`
  sits in, and no role link names an organization (ADR-0137).
- **An outside service names every caller one way.** mvmd's node asks
  of `Sandbox::Caller`s, the registration naming each by
  `grn:<org>/sandbox/caller/<name>` (ADR-0348), and the sandbox actions
  apply to no other principal type.

## Decision

1. **The actor is a field of the contract, not of the context.**
   `EvaluateRequest`, `Evaluation` and `EvaluationsRequest` carry an
   `Actor` of `type`, `id` and `iss`; an entry's replaces the
   request's. AuthZEN's binding takes `context.actor` out of the context
   before anything else reads it and moves it there. A gRPC caller
   that puts `actor` in its context is refused by the schema, as any
   undeclared key is.
2. **An actor is refused unless it names a bot garam issued for.**
   `type` is `bot`; `id` is a GRN whose type is `Iam::Bot`; and `iss`,
   where it is not empty, is the issuer the service verifies its
   callers' tokens against. An empty `iss` is not checked at all: the
   spec leaves `properties` out where the `act` names no issuer, so
   such an actor is read on its `type` and `id` alone. A refused actor
   refuses the question, as a missing field does, so a batch answers
   it in its entry. An action's property named `actor` is refused too,
   so an outside service's action cannot carry one into the context.
3. **The actor is trusted as far as the caller's authentication.** The
   service does not check that the bot belongs to the subject: its
   store holds a bot's organization and no owner, and a bot under
   `root` has no record at all until the bot records gain their owner
   (S4 of the plan). The issuer checks the owner at the exchange
   (ADR-0362 decision 4, check 3), so an `act` passed on from a token
   garam signed already names the owner's bot; a caller that builds an
   actor itself is answered on its word. Checking the pair here waits
   for S4; ADR-0368 decision 7 does it.
4. **The bot's side is the question asked with the bot as principal**,
   against the same stores, permits and `without_permits` as the
   subject's: `Iam::Bot` named by its GRN, or, for an outside service,
   the caller the registration names by the bot's GRN, so an
   organization's permit for a bot on a Sandbox names that caller. The
   two answers join as one: an allow names the permits of both, a deny
   the reasons of each side that denied.
5. **An organization's own side is tenant isolation alone, decided
   beside Cedar.** Where the subject is an `Iam::Org`, or an outside
   service's caller named by an organization's GRN, its side allows
   where the resource's organization is that organization and denies
   naming `tenant-isolation` otherwise; a resource the store does not
   hold lies in none. No permit is read for it, and the organization's
   guardrails reach the bot's side. The schema does not admit
   `Iam::Org` as a principal, which amends ADR-0362's consequence that
   it does.
6. **An organization with no actor is refused as a principal no action
   applies to** (ADR-0167), which is what an `Iam::Org` subject was
   already answered, and now for an outside service's caller named by
   an organization's GRN too.
7. **A denial's record names its actor.** `audit_records.actor` holds
   the bot's GRN, on a denial alone and within the bound of its other
   fields, and the read answers it. A denial with an actor is a record
   of its own; one with none keeps the identity it had, so the
   records of the hour the migration lands in still collapse.
8. **A question with no actor is answered as before**, the organization
   of decision 6 aside.

## Rejected alternatives

- **Admit `Iam::Org` to every action and permit it what its
  organization holds in the system tier.** It needs garam's `lib/grn`
  to move first, a permit beside tenant isolation and a change to
  tenant isolation itself, to state what one comparison of two GRNs
  states. It can be taken later should an organization need its own
  policies as an owner.
- **Leave the actor in the context and strip it in the engine.** Every
  caller of the engine, the access report included, would carry a key
  only the service reads.
- **Name the bot as `Iam::Bot` for an outside service too.** No sandbox
  action applies to `Iam::Bot`, so every question with an actor would
  be refused.
- **Check the bot's owner in the service now.** The store holds no
  owner, and inferring one from the role links would pass a declared
  bot and a registered bot of the same organization alike.
- **Accept an actor of any issuer.** A node passes on whatever `act`
  its caller's token carries; an `act` another issuer wrote names a bot
  garam never declared.

## Consequences

- garam's own callers send the actor through
  `platform/internal/policydecision`'s `Question.Actor`, and the Go
  client carries the field once `lib/policy-sdk-go` is generated again.
- An organization's bot reaches what its own role links and its
  organization's policies allow inside that organization, and nothing
  of another's: the bot's side reads tenant isolation too.
- The audit record gains a column, migration `000009`.

## Signs the decision was wrong

- An organization wants to narrow what it does as an owner apart from
  what its bots hold, which needs it as a Cedar principal after all.
- An actor reaches the service for a bot its subject does not own,
  which says the pair must be checked here before S4.
- A node sends an actor whose `iss` is garam's under another spelling,
  and questions are refused that should be decided.
