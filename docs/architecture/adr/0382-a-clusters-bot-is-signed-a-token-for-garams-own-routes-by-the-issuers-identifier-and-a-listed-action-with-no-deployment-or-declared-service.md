# ADR 0382: A cluster's bot is signed a token for garam's own routes by the issuer's identifier and a listed action, with no deployment or declared service

> Status: accepted; amends ADR-0362 decision 4; amended by
> [ADR-0388](./0388-a-bot-mails-another-bot-of-its-organization-by-the-registered-bots-mail-routes-on-a-cluster-too-and-a-cluster-bots-token-may-comment.md)
> (decision 2: the list holds `iam:document.comment` too)
> and its list added to by
> [ADR-0392](./0392-each-of-a-bots-switches-is-a-row-garam-keeps-and-a-permit-it-writes-each-act-is-one-operation-asked-of-the-owner-and-the-bot-and-what-a-bot-gives-is-judged-under-one-lock.md)
> and
> [ADR-0394](./0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)
> and
> [ADR-0473](./0473-the-managing-routes-take-a-bots-token-as-a-session-who-gives-a-right-is-asked-for-it-with-its-owner-under-one-lock-and-one-list-answers-the-access-log-from-both-databases.md)
> Date: 2026-12-22

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

## Context

- [ADR-0362](./0362-a-bots-token-names-its-owner-as-sub-and-the-bot-as-act-is-issued-by-exchange-for-one-audience-and-ten-minutes-and-a-decision-asks-the-owner-and-the-bot.md)
  decision 2 has one exchange answer a bot's token for any audience,
  garam's own included, and
  [ADR-0374](./0374-garams-own-routes-accept-a-bots-delegated-token-beside-a-proof-of-its-key-read-the-three-switches-on-every-request-and-ask-the-policy-service-with-the-owner-and-the-bot.md)
  has garam's own routes accept that token with the issuer's identifier
  as `aud`.
- Decision 4's check 4 asks that the audience be a service the bot's
  declaration names, and check 5 that each scope be an action of that
  service. Garam is no app's deployment and no declaration names it, so
  the exchange refused every cluster bot's request for garam's own
  audience as `invalid_target`. A bot placed on a cluster could then
  read neither its mailbox nor its chat with the delegated token.
- The exchange and the routes were each tested with the other's side
  substituted, so no test met the refusal.

## Decision

1. **Check 4 at garam's own audience is the issuer's identifier,
   compared whole.** Where the request's `audience` equals
   `GARAM_IDENTITY_ISSUER`, no deployment is looked up and no declared
   service is asked for: every bot a live declaration places may reach
   garam. The comparison comes before the deployments are read, so a
   deployment configured under the same audience does not replace this
   rule. An audience that differs in any character is read as a
   deployment's, as before.
2. **Check 5 at garam's own audience is a list of actions, and the list
   holds `iam:message.send` alone.** That is the action the mailbox, the
   chat turns and a message post ask for. Any other name refuses the
   whole request as `invalid_scope`, another `iam` action and a mixed
   scope included. A new action is added to the list by name with the
   route that needs it.
3. **Every other check stands as it was**: the subject token, the
   workload proof, the rate limit, the installation's hosting, the bot
   assertion, the live declaration, the owner and the `jti` spent once.
   Garam's own routes are level 2 (ADR-0374 decision 6), so an
   organization's bot passes the owner's level.

## Rejected alternatives

- **Registering garam as an app's deployment.** Each organization would
  need an installation of it and each declaration would have to name it,
  for a route every placed bot needs.
- **Every action under `iam:`.** Those include changing members,
  policies and bots. The policy service would still decide each one, and
  the token would no longer say what it was asked for.

## Consequences

- A cluster's connector must be given the issuer's identifier as its
  garam audience, not the machine listener's origin, which is a
  different value and is refused.
- A route of garam that takes a cluster bot's token for another action
  needs that action added here first.

## Signs the decision was wrong

- The list grows to most of the `iam` actions, which would make it a
  second catalogue.
