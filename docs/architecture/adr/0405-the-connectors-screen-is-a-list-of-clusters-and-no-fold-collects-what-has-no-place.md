# ADR 0405: The connectors screen is a list of clusters, and no fold collects what has no place

> Status: accepted
> Date: 2026-12-23

It supersedes
[ADR-0354](./0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)
decision 5. Its other decisions stand.

## Context

Below the cluster list sat one folded "Advanced" section holding model
routes, plugin registries, trusted signers and a link to the connector
program's own page. Organization settings and the bot form each had a
fold of the same name. The owner decided on 2026-12-23 that a screen
holds what is to be done now and its button, that "Advanced" is not a
place to collect things with no home, and that one piece of information
is shown on one screen. No organization had a plugin registry or a
trusted signer stored when this was decided.

Keeping the sections folded was the alternative. It keeps a web way to
set a registry credential and a signer, for nobody who used one.

## Decision

1. **Bot clusters is one list and nothing else.** A row is a cluster's
   name, one state, the number of bots it runs, which opens the bot list
   narrowed to it, and a menu with Update and Disconnect. A cluster has
   no page of its own.
2. **A broken model path is said as the row's state,** and only where
   the connected cluster reports it. A working one is not mentioned.
3. **The web has no screen for model routes, plugin registries, trusted
   signers or the connector program.** The connector program's addresses
   lead to the cluster list. The server keeps what these screens called.
4. **The two acts on every cluster sit in the list's own menu:**
   blocking their bots from garam, which can be allowed again, and
   removing every cluster's connection, which cannot be undone.
5. **No fold is called "Advanced".** Settings show the identifier under
   General, and the bot form's fold is named for the namespace it holds.

## Consequences

- A registry credential or a trust policy is set through the API until a
  screen that uses it needs one.
- The connector's instance pages are unreachable in the web, so a
  cluster's key is revoked or its token reissued through the API, or the
  cluster is disconnected and registered again.
- Update opens the upgrade guide: garam never calls a cluster.

## Signs the decision was wrong

- People ask where to set a plugin registry or a trusted signer.
- A cluster whose token expired before it registered is disconnected and
  made again because nothing offers a new token.
