# ADR 0315: A member's acceptance of a bot request approves their PC as its host, and leaving the organization revokes it

> Status: accepted
> Date: 2026-12-15

Drafted for #2837, under #2794. It widens
[ADR-0082](./0082-a-standalone-host-runs-its-agent-under-a-supervisor-an-administrator-approves-by-its-keys.md)
and
[ADR-0257](./0257-an-organization-asks-a-member-to-create-a-bot-and-an-acceptance-creates-it-as-the-organizations-own-agent.md),
and replaces neither.

## Context

ADR-0257 lets an organization ask a member to create a bot: accepting
creates the bot as the organization's agent, with an execution in a
new lineage and no assignment, so nothing can run it. ADR-0082 is the
only way a host outside garam's clusters gets a supervisor's credential:
an administrator with `iam:bot.enroll` approves the SHA-256 of a
bootstrap secret the host keeps, and the host spends it on the machine
listener. A member who accepted a request had no way to run the bot on
their own PC without a second approval from an administrator, who had
already agreed when they asked.

## Decision

1. **The member's acceptance is the approval.** No administrator
   approves the PC again. A member approves their own PC as the host of
   a request they accepted with
   `POST /v1/me/bot-creation-requests/{request}/host`, which takes the
   PC's request identifier, its host name, an expiry within 24 hours and
   the SHA-256 of the bootstrap secret, as `approveAgentEnrollment`
   does. The approval row records the request in the nullable
   `agent_enrollments.bot_request_id`; `request_id` already names the
   host's own identifier. The answer names `enrollmentUrl`, the machine
   listener's `enrollStandaloneAgent`, derived from the deployment's
   machine token URL; a deployment that names none answers 503.
2. **The approval is read again on every use.** `enrollStandaloneAgent`
   skips `iam:bot.enroll` for a member's approval and instead reads,
   under a share lock on the membership in the enrollment's own
   transaction, that the request is still accepted, still the
   approver's, and that the approver is still a member, and that the
   bot is the one the request created. Anything else is 403, a replay
   included. Only the approver's own request is hostable: another
   member's, a refused, withdrawn or lapsed one is 404 at approval.
3. **It binds the bot the request created, at the epoch it is free
   at.** While nothing holds it, the enrollment moves the execution to a
   fresh lineage and assigns it at epoch 1. Once a supervisor of an
   earlier hosting has been revoked, a new hosting takes it at the next
   epoch from that supervisor, as a replacement does. While a current
   registration holds it, the approval is 409: one host at a time.
4. **Leaving the organization revokes.** Removing a member revokes every
   supervisor their approvals registered, after the removal and before
   the answer, and waits for the policy service's deletes as a revoke
   does. The bot stays the organization's agent with no host, which
   another member can host.
5. **The isolation is the supervisor's.** `agent_supervisors.isolation`
   is `isolated`, `on_this_pc` or `unknown`, the registered bots' words
   (ADR-0251), `unknown` until the host tells it. The member's PC sets it
   with `PUT /v1/me/bot-creation-requests/{request}/host/isolation`. The
   console's list of hosts shows it, and for a member's hosting whose PC
   it is; its revoke stays as it was.
6. **Stopping is not giving back.** A stop halts the bot on the PC and
   keeps the supervisor and its credential, so the organization still
   sees the PC as the host. Giving back calls
   `DELETE /v1/me/bot-creation-requests/{request}/host`, a real revoke of
   the current supervisor, then removes the local bot, its tag and the
   keyring entries.
7. **The desktop hosts the bot as it runs a registered bot.** Its
   `internal/hostedbot` keeps each hosting and finishes what one lacks in
   the order of ADR-0255's activation: the approval, kept before it is
   sent so a retry sends the same one; the local bot, seeded with the
   request's SOUL alone; the organization's tag; containment; the
   enrollment, whose credential goes to the keyring alone, after which
   the bootstrap secret is forgotten; the bot's own hosts declared again;
   and the isolation last. Neither
   secret is written to a file, a log or the bot's environment. An
   enrollment refused as unauthenticated drops the approval so the next
   try makes a new one. The app finishes unfinished hostings every
   carrier round, and leaving an organization on the PC gives its hosted
   bots back and forgets their keys whatever the platform answers.
8. **A hosted bot stands as a registered one.** The PC's rule table, the
   permission rule that keeps an organization's bot to its channel, the
   owner's tools and the material records read a hosted or stopped bot as
   an active registered bot of its organization, and a given-back one as
   ended, so no path from the organization's bot to the owner's own mail,
   workspace or bots opens.

## Consequences

- The acceptance screen must show, before the member accepts, that the
  bot runs on their PC, what it uses and how it is isolated (#2794).
- An administrator sees each member's PC hosting a bot and can revoke
  it from the console at any time; the PC learns of an administrator's
  revoke only when its next call is refused.
- The organization's site decisions do not narrow a hosted bot yet:
  `checkBotPermissions` knows declared and registered bots, not the
  agents ADR-0257 creates. Once its credential is held, the bot declares
  the hosts it was made with, its engine's model hosts, and nothing more.
- A hosted bot carries no organization mail, since it has no
  registration of ADR-0255.
