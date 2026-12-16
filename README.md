# garam-server

garam's server side: everything that runs only on our own systems.

- **Owns:** the platform API and its database, the web console, garam.sh,
  the policy service, and the deployment of all of them.
- **Does not own:** what runs on a user's computer or cluster. The
  desktop app, CLI, bot runtime, operator, connector, API contracts and
  SDKs are in [garam](https://github.com/garamsh/garam).
- **Dependency rule:** this repository uses garam's tagged modules and
  contracts. garam never imports this repository.

The code still lives in garamsh/garam and moves here with its history
(garamsh/garam#3013).

Private. All rights reserved.
