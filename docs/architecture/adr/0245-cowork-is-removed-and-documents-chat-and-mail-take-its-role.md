# ADR 0245: cowork is removed, and Documents, chat and mail take its role

> Status: accepted
> Date: 2026-12-12

Drafted for #2655, whose goal is the decision. The number is the one
the PM reserved there. It supersedes
[ADR-0127](./0127-cowork-is-a-service-where-people-and-agents-co-edit-message-and-work-through-tools-an-ai-can-use.md),
[ADR-0128](./0128-a-cowork-channels-participants-narrow-what-the-platform-allows-and-grant-nothing.md),
[ADR-0129](./0129-cowork-acts-in-each-organization-as-a-principal-the-platform-issues-with-it-proving-one-deployment-key.md),
[ADR-0139](./0139-an-open-cowork-websocket-is-asked-again-within-a-stated-bound.md),
[ADR-0166](./0166-a-cowork-create-or-delete-answers-after-the-policy-service-holds-the-change.md)
and
[ADR-0215](./0215-cowork-is-members-documents-and-mentions-and-a-mention-is-the-only-call.md)
in full, and
[ADR-0133](./0133-garam-is-the-one-client-cli-and-carries-every-services-commands-from-garam-cli.md),
[ADR-0135](./0135-the-site-hands-a-sign-in-to-a-fixed-list-of-apps-and-cowork-shares-one-host-split-by-path.md)
and
[ADR-0224](./0224-the-console-sidebar-is-chat-documents-and-bots-and-settings-holds-the-rest.md)
in part, each in the place named under Decision.

## Context

- cowork was a service of its own: a server, a web app, a client SDK, a
  `garam cowork` and a `garam mcp` command, an installation and a
  machine principal per organization, four resource types (page,
  channel, task, artifact) and their `cowork:*` actions, and a host the
  site handed a sign-in to.
- On 2026-12-12 the owner decided that cowork's role is taken by
  Documents, chat and mail (#2655). The document hub and desktop
  Documents are decided in
  [ADR-0228](./0228-a-documents-yjs-state-lives-in-the-hubs-database-and-a-bot-edits-through-the-hubs-tools-over-the-version-it-read.md);
  chat and mail are not cowork either.
- The removal is staged: #2656 removed the trees, the build, the
  release, the stack and the client CLI, and added migration 000105,
  which deletes the platform's cowork app and its installations. What
  was left is the sign-in handoff, the authorization vocabulary, the
  console menu and these documents (#2655).

## Decision

1. **cowork is removed from the repository.** Nothing builds, deploys,
   releases, installs or documents it. ADR-0127, ADR-0128, ADR-0129,
   ADR-0139, ADR-0166 and ADR-0215 are superseded in full.
2. **The site hands a sign-in to the console alone.** The `app`
   choice of ADR-0135 decision 2 keeps its form (an absent `app` is the
   console, any other value is refused) with one member, and its host
   split by path, `GARAM_COWORK_URL` and `site.coworkUrl` go.
3. **The policy service serves two manifests, `iam` and `codehub`.**
   `Cowork::*`, the `cowork:*` actions, the `cowork` caller and the
   `cowork-*` permission resource types are removed; no role holds a
   cowork action.
4. **The console menu is Bots, with Settings below.** ADR-0224's Chat
   and Documents entries, which were plain links to cowork, go with
   the app they linked to, and the `COWORK_WEB_URL` setting with them.
   The rest of ADR-0224 stands.
5. **`garam` carries no cowork or MCP command.** ADR-0133's cowork
   commands are superseded; the rest of it stands.
6. **Migrations stay as they were written.** The ones that named cowork
   are history, and migration 000105 removes its data.

## Consequences

- A sign-in cannot be handed to any app but the console, and the
  deployment's values lose `site.coworkUrl`. An environment that sets
  it keeps working until its next upgrade, which deletes the line,
  since the chart no longer reads it.
- The generated GRN catalogue and the registry name two services.
- Documents, chat and mail are each decided and built by their own
  records; until they are, nothing in garam offers a page, a channel, a
  task or an artifact.
- Registry images, buckets and cluster resources outside the repository
  are not touched by this change and are cleaned up by their owner.

## Signs the decision was wrong

- A person or an agent asks where pages, channels, tasks or artifacts
  went and the answer is not Documents, chat or mail.
- A second app needs the sign-in handoff, and the one-member `app`
  choice is widened again to carry it.
- A service other than `codehub` is declared to the policy service and
  copies cowork's shape, in which case the decision to drop that shape
  was not shared.
