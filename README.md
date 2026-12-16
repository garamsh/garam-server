# garam-client

Everything of garam that runs on a user's own computer or cluster.

- **Owns:** the desktop app, the `garam` CLI, the bot runtime and its
  operator, the connector, the API contracts and SDKs both sides use,
  and the shared design package.
- **Does not own:** garam's server, web console and site (the
  `garamsh/garam` repository), microVMs
  ([mvmd](https://github.com/garamsh/mvmd)) and the
  [egress gateway](https://github.com/garamsh/egress-gateway).
- **Dependency rule:** the server uses this repository. Nothing here
  imports the server.

The code still lives in garamsh/garam and moves here with its history.
The issues say what is next.

No license is granted yet. All rights reserved.
