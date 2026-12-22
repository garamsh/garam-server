# ADR 0362: A bot's token names its owner as `sub` and the bot as `act`, is issued by exchange for one audience and ten minutes, and a decision asks the owner and the bot

> Status: accepted; amended by
> [ADR-0367](./0367-the-policy-service-takes-context-actor-before-the-schema-decides-an-organizations-side-by-tenant-isolation-and-records-a-denials-actor.md)
> and, in decision 4,
> [ADR-0382](./0382-a-clusters-bot-is-signed-a-token-for-garams-own-routes-by-the-issuers-identifier-and-a-listed-action-with-no-deployment-or-declared-service.md)
> Date: 2026-12-21

Decision (sauce, 2026-12-21, cupa summary). A bot's authority is
delegation, with no second model beside it. A bot acts inside its
owner's permissions, and a bot that needs more than a person holds is
owned by an organization. The owner still marks who answers for a bot
and who may stop it. This changes the decision of 2026-12-16 that
[ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
records: "ownership marks who answers for a bot and who may stop it,
nothing more" and "no permission reads ownership" no longer hold, and
"a bot does no more than its owner" returns.

The same day's correction (sauce, 2026-12-21, cupa summary) fixes three
places. The owner, the token's `sub`, is a person or an organization,
and a team may be one later. The device is where the owner
authenticated once and which obtains tokens: a desktop or a cluster.
The bot is `act`. A cluster is a device and never an owner, and the
device a token came from is recorded in the token and is not its `sub`.

Decided the same day (cupa): a cluster's device authenticates by a
SPIFFE SVID or by a projected ServiceAccount token, garam takes both,
the operator's default is the projected token, and ADR-0337 is not
changed.

The standard this follows is garamsh/specs `bot-identity/`
(garamsh/specs#1), and the client's side is garam ADR-0367.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **The exchange exists and names the bot as the subject.** The machine
  listener's token endpoint answers a connector's RFC 8693 exchange
  with an opaque `garam_bt_` token whose `sub` is the bot and whose
  `act.sub` is the connector's instance, bound by DPoP to the key of
  the bot's process and accepted for an hour
  ([ADR-0189](./0189-a-bot-garam-declares-is-an-iam-principal-whose-connector-exchanges-for-its-token-and-one-cedar-policy-decides-what-it-may-do.md),
  [ADR-0191](./0191-every-token-garam-issues-to-a-bots-process-is-bound-to-that-processs-key-by-dpop.md)).
  The bot's process exchanges that token for a JWT of an app's
  audience, `sub` the bot again, an hour long and bound to no key
  ([ADR-0209](./0209-a-bots-token-for-an-apps-deployment-is-an-unbound-jwt-of-garams-issuer.md)).
  RFC 8693 §4.1 gives `act` to the party acting and `sub` to the party
  acted for, so both tokens name them the other way round.
- **A system that reads `sub` alone meets a principal it has never
  seen.** Each such system must grant the bot something of its own,
  and nothing in the token says whose bot it is.
- **A bot registered from a PC holds a secret with no end.** Its
  credential, `garam_rbt_`, is a bearer value that lives until its
  owner rotates it (ADR-0255), kept in the PC's keyring.
- **A person's session is bound to no key.** The desktop signs in by
  the authorization code with PKCE and keeps an access token and a
  refresh token that is replaced at each use and lapses 30 days after
  it (ADR-0120, garam ADR 0340). Whoever copies the file holds the
  session.
- **A decision has one principal.** The policy service validates a
  request against the Cedar schema, so a context member the schema
  does not declare refuses the request, and `Iam::Org` is a principal
  of no action. What a bot may do is already written as policy: its
  worker role link and its organization's forbids and permits
  (ADR-0351).
- **Programs outside our servers prove no SPIFFE identity to garam**
  ([ADR-0337](./0337-programs-inside-our-servers-authenticate-each-other-by-spiffe-mutual-tls-and-callers-outside-keep-their-keys-and-short-tokens.md)).
  A cluster's connector registers once with a one-time token and a key
  it made, and exchanges `private_key_jwt` assertions after that
  (ADR-0184, ADR-0192).
- **No token or key may enter a bot's workspace.** A snapshot copies
  the workspace's memory and disk, and the engine inside reads both
  (mvmd ADR 0187, ADR 0123). The egress gateway holds what the
  workspace's requests carry and asks a token broker for it
  (sluice ADR 0008): the cluster's connector, or the desktop on a PC.

## Decision

1. **Every bot has one owner, a person or an organization, and acts
   inside what that owner may do.**
   - A bot an organization declares on a cluster is owned by the
     organization.
   - A personal bot registered with an organization is owned by the
     member who registered it.
   - A personal bot outside any organization is owned by the person,
     and garam keeps a record of it, which it has not until now: the
     person's device declares it with the person's session and garam
     draws its identifier, `grn:root/iam/bot/<id>`.

   The identifier of a bot is its GRN and does not change with its
   owner; the owner is a column of the bot's record. An identifier
   garam draws carries no meaning. One an organization writes into a
   declaration is the organization's to keep free of a person's name.
2. **A bot's token is a JWT of the issuer with these claims.**

   | Claim | Value |
   |-------|-------|
   | `iss` | the issuer (ADR-0334) |
   | `sub` | the owner's GRN, the value the owner's own token carries |
   | `aud` | one string, one service |
   | `iat`, `exp` | at most 600 seconds apart |
   | `jti` | the token's own identifier |
   | `client_id` | the device that asked: a cluster's instance GRN, or a desktop's registered client |
   | `sid` | a desktop's session row, absent for a cluster |
   | `device` | the device as the standard's object: its `id`, its `kind`, `desktop` or `cluster`, its `attestation` and `managed` |
   | `org` | the organization the bot is under, absent for a bot under `root` |
   | `scope` | action names of the audience's service, at least one |
   | `act` | `iss` the issuer, `sub` the bot's GRN, `sub_profile` `ai_agent` |
   | `cnf` | `jkt`, the thumbprint of the key the token is bound to |

   Where a bot acts for another bot the earlier `act` nests inside,
   four deep at most. A nested `act` is a record: no decision of garam
   reads one, and no exchange widens on one. The place a bot runs,
   which was `act.sub`, is `client_id`. One exchange answers the token
   for any audience, garam's own included, so the opaque bot token and
   the second exchange behind it go.
3. **The exchange names the device's token as the subject and the bot
   as the actor.** `grant_type` is RFC 8693's. `subject_token` is the
   access token of the device that holds the owner's standing: a
   desktop's session's, or a cluster's instance's. `actor_token` is
   the standard's bot assertion, a JWT of at most 60 seconds the
   device signs with its own key: `sub` the bot's GRN, `aud` the token
   endpoint, a `jti` spent once, and `cnf.jwk` the public key to bind.
   `audience` names one service and `scope` what is asked. A desktop
   asks at the issuer's token endpoint and a cluster at the machine
   listener's. The request does not name the owner: garam reads it
   from the bot's record. No refresh token is answered.
4. **Six checks, all of which pass before a token is signed.**
   1. The subject token is live, and its owner is not stopped: a
      person's account stands and, for a registered bot, their
      membership; an organization stands.
   2. The device is not cut: the session row is live and bound to the
      key that proved this request, or the instance and its key are
      live.
   3. The bot exists, is switched on and belongs to that owner at that
      device: the session's person owns it, or a live `Bot` declaration
      places it on that instance.
   4. The audience is one the bot may reach: a service its declaration
      names for a declared bot, and one its record lists otherwise.
   5. Each scope is an action of that audience's service which the
      policy service permits the bot (decision 6's second question). A
      request with no scope is refused.
   6. The bot assertion is signed by that device's key, is not
      replayed and carries a key to bind.

   Every answer, issued or refused, is a credential event naming the
   owner, the bot, the device and the audience.
5. **The token is bound to a key held outside the bot's workspace.** The
   egress gateway makes a key for each bot, holds it in memory alone and
   signs an RFC 9449 proof with each request that carries the token. Its
   broker puts the public JWK into the bot assertion it signs, and garam
   writes its thumbprint as `cnf.jkt`. garam pins no bot to a key: a
   gateway that starts again has a new one, and the next exchange names
   it. The answer says whether the audience's app checks proofs, so the
   gateway sends the token as `DPoP` with a proof or as `Bearer` without
   one. A bot's own runtime, which is outside the workspace, keeps the
   proof of its process's key for its calls to garam, as ADR-0191 has
   it.
6. **A decision for a bot asks two questions and permits where both
   do.** A caller of the policy service sends the token's `sub` as the
   subject and the bot as `context.actor`, a type and a GRN. The
   service evaluates the action on the resource once with the owner as
   principal and once with the bot, and denies where either does. The
   bot's side is its limit, and it is what the bot holds today: its
   role links and its organization's policies (ADR-0351 decisions 1 and
   6 stand). `context.actor` is read by the service and is not passed
   into Cedar's context. An organization as owner is permitted what
   lies inside the organization, so tenant isolation is its side. A
   subject that is an organization with no actor is denied: an
   organization does nothing by itself. A question asked about a bot
   and not by a token, the desktop's check of what an organization
   allows a registered bot (ADR-0248), keeps the bot as its subject.
7. **A token whose owner is an organization is issued only for an
   audience that sends the actor.** An app's record says which of
   three levels it is at: it reads `sub` alone, it records `act`, or
   it sends `act` to the decision and checks scope and proof. garam
   itself is at the third. A person's bot is issued a token for an app
   of any level, since a system that reads `sub` alone then sees the
   person.
8. **A device is a session bound to a key, or a cluster's instance
   proved by a workload identity.** A native client's code redemption
   and each refresh carry a DPoP proof, and the session row keeps the
   key's thumbprint. A refresh token unused for 90 days lapses. A
   cluster's device is its instance, registered once as ADR-0184 has
   it, and the registration also records what its workloads prove
   themselves by. garam takes two:
   - a projected ServiceAccount token, checked against the keys of the
     cluster's own OIDC issuer the registration names, which is the
     operator's default;
   - a SPIFFE SVID of the cluster's own trust domain, checked against
     the bundle the registration names, for an installation that has
     SPIFFE.

   Either proves the instance at an exchange. ADR-0337 stands: the
   trust domain is the organization's, and garam hands it no SVID of
   ours and none of our bundle. What proves inside the cluster that a
   Sandbox is bot X stays the cluster's, checked by its connector.
9. **Three switches, each read at the exchange.** Stopping the owner
   refuses every bot of that owner. Cutting a device, by revoking its
   session or its instance, refuses every exchange from it and leaves
   the owner's other devices working. Switching one bot off refuses
   that bot alone, and it can be switched on again. garam's own routes
   read the three again on every request. A token already issued for
   another service lives to its `exp`.

## Rejected alternatives

- **Keep the bot as `sub` and carry the owner in a claim of garam's
  own.** It is the decision of 2026-12-16. Every system that reads
  `sub` alone would still meet a principal nobody granted anything.
- **Issue both shapes, as Entra Agent ID and Google do.** Two token
  shapes and two paths in every app, and a bot that may pick the wider
  one. It can be added later without changing the delegated token.
- **Pass `context.actor` into Cedar and let policies name it.** Every
  action's `appliesTo` would declare it, and each organization would
  write the limit a second time beside the role links that already
  say it.
- **Make the cluster the owner of the bots on it.** A cluster is where
  a bot runs. An organization that moves a bot to another cluster
  would change who the bot acts for.
- **Have the gateway sign a proof for garam's token endpoint.** It
  would need garam's endpoint and nonce inside a gateway that names no
  controller. The device that signs the key into its bot assertion is
  already authenticated and may already ask for that bot's token, so a
  key it names gives it nothing more.
- **Register each desktop as a client with a record of its own.** The
  session row already has a name, a list its person reads and a
  revocation, and ADR-0349 deleted the last record of a PC.

## Consequences

- This supersedes in part:
  - ADR-0351: its opening rule that an owner is a person, and
    decision 3, "no permission reads ownership", for a call a bot
    makes. Its roles, its links and its removal of the platform's
    owner comparisons stand.
  - ADR-0189 decision 2 and ADR-0192 decision 10: the exchange's
    subject and actor, and `act.sub` as the instance.
  - ADR-0191: the key is the gateway's for what a workspace sends.
  - ADR-0209 in full: no unbound token is issued.
  - ADR-0334 decision 2: a delegated token lives 600 seconds.
  - ADR-0255: a registered bot's credential goes.
  - ADR-0120: an unused refresh token lapses after 90 days, not 30.
- A service that reads `sub` alone treats a person's bot as the person
  for up to ten minutes, whatever the scope says. That is the cost the
  owner's decision accepts, and decision 7 keeps it from being a whole
  organization.
- A person's account has no stopped state today and neither has an
  organization; the first switch needs one or uses deletion.
- The audit records and credential events gain an actor column, and
  garam is itself an app that records `act`.
- The schema admits `Iam::Org` as a principal, with the denial of
  decision 6.
- codehub decides for `sub` and ignores `act` (codehub ADR 0087), so an
  organization's bot reaches codehub only once codehub sends the
  actor.
- A switch stops garam's own routes at once and another service within
  ten minutes. A gateway may reuse a token it holds for five.

## Signs the decision was wrong

- People make an organization of one so that a bot may do what they
  cannot grant it, which says the owner as ceiling is the wrong line.
- A bot bound to a key its broker chose is used from a second place,
  which says the binding needs the gateway's own proof.
- Organizations write a bot's limit twice, as role links and as scope
  lists, and the two drift.
- An app stays at the first level because sending the actor is too
  much work, and organization bots cannot reach it.
- The two evaluations disagree in ways an access report cannot
  explain to an administrator.
