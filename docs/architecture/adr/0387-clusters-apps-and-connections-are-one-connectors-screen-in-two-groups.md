# ADR 0387: Clusters, Apps and App connections are one Connectors screen in two groups

> Status: accepted; amended by
> [ADR-0466](./0466-the-screens-that-manage-an-organization-are-the-garam-console-a-menu-apart-from-the-work-apps.md) (what "app" means, decision 6)
> Date: 2026-12-22

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

## Context

The console's Admin menu listed Clusters and Apps, and App connections
was a view under Apps
([ADR-0354](./0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md),
ADR-0384). The desktop calls what bots connect through a connector and
keeps "app" for the program itself. The connector program's instances
were listed twice, on Clusters and on its app's page. The owner asked
for one word, and the screen's shape was set for the version after
0.1.0.

## Decision

1. **The Admin menu lists one entry, Connectors,** in place of Clusters
   and Apps. Its address is `/console/orgs/{org}/connectors`, offered
   where the caller may read any of what the three listed.
2. **The screen has two groups.** Services holds the connected accounts
   and the connectors an organization may install, save the connector
   program. Bot clusters holds the clusters the organization's bots run
   on, one row each.
3. **Each group keeps the permissions its lists had.** A list the caller
   is refused is said in its group, and the other group is shown.
4. **A cluster is listed in Bot clusters alone.** The connector
   program's and a bot-hosting connector's own page lists no instance
   and links to that group. The connector program's version and last
   contact are on the cluster's own page, and the program's page is
   reached from the group's folded Advanced section.
5. **Register a cluster installs the connector program where it is not
   installed,** in the screen's own dialog, in place of leading to the
   program's page (ADR-0354 decision 4). The rest of that decision
   stands.
6. **The console says "connector" and never "app",** which means the
   desktop program only. API paths, permission actions and the names in
   code keep `app`, `installation` and `connection`.
7. **Every old address leads to its place on the new screen:**
   `clusters`, `apps` and `connections` under an organization, and every
   page under the first two, with the query kept, so a link in a
   notification or a mail still opens. The redirects are temporary ones.

## Consequences

- garam's callback for a finished connect still answers the old
  `connections` address, and the redirect carries its query to the
  screen.
- The web attaches no MCP server by address: the console has no API
  for it, so the folded Advanced part the desktop has for this is not
  built here.
- The desktop's words do not change.
