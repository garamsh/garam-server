# garam-server

garam's server side: everything that runs only on our own systems.

- **Owns:** the platform API and its database, the web console, garam.sh,
  the policy service, and the deployment of all of them.
- **Does not own:** what runs on a user's computer or cluster. The
  desktop app, CLI, bot runtime, operator, connector, API contracts and
  SDKs are in [garam](https://github.com/garamsh/garam).
- **Dependency rule:** this repository uses garam's modules, packages
  and contracts at one pinned version. garam never imports this
  repository (ADR-0333).

The code moved here from garamsh/garam with its history
(garamsh/garam#3013). `make ci` runs every module's gate from a fresh
clone; `make affected BASE=origin/dev` names the modules a change
reaches.

Private. All rights reserved.
