# ADR 0222: A personal connector signs in with the device flow of a client garamsh registers, and keeps its refresh token in the keyring

> Status: accepted
> Date: 2026-12-11

Drafted for #2385, which reserves no number: 0222 is the next free one
on `dev` and in the open pull requests when this is written.

## Context

- [ADR-0219](./0219-the-first-release-is-a-local-hub-in-the-desktop-core-that-treats-bots-and-the-owner-as-participants.md)
  decision 16 signs a personal connector in "by OAuth (authorization
  code with PKCE, in the system's browser)", with a registered client
  identifier where a service registers no client dynamically. Decision
  1 lets the hub listen on the network only for that sign-in's
  redirect. `desktop-hub.md` §Open questions left open who registers
  the clients the app ships.
- **GitHub's official remote MCP server** (`https://api.githubcopilot.com/mcp/`)
  is the first. It handles no authentication itself, supports no
  dynamic client registration, and takes any valid GitHub token as a
  bearer. A host in an environment it does not control registers an
  app of its own.
- **GitHub's web flow wants a client secret.** Its token exchange takes
  a PKCE `code_verifier`, but still lists `client_secret` as required.
  An app on the owner's computer keeps no secret. GitHub's **device
  flow** needs only the client identifier: the app shows a code, the
  owner enters it at `https://github.com/login/device`, and the app
  asks for the token until they approve
  ([GitHub's documentation](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps)).
- **GitHub's tokens may or may not expire.** An OAuth App's tokens are
  long-lived unless the app is set to issue expiring ones, which last
  8 hours with a refresh token good for 6 months. A refresh needs no
  secret for a token the device flow issued, and using a refresh token
  takes it and the old access token back.
- The lead decided it on #2385 (2026-12-10): an OAuth App registered
  under the garamsh organization, with the device flow, no client
  secret and no local callback server. Sign-in asks for the scopes
  `repo`, `read:org` and `read:user`. The client identifier is a
  public value kept in the repository. The app "Garam Desktop" is
  registered, client identifier `Ov23liYHx1pem41sWsLt`.

## Decision

1. **A personal connector of a service is signed in to with OAuth's
   device authorization grant** (RFC 8628). The OAuth client is one
   the garamsh organization registers with the service, public, with
   no secret. The app keeps the client's identifier, the service's two
   endpoints, its MCP server and the scopes it asks for in the
   repository, as a provider. GitHub is the first provider: its OAuth
   App "Garam Desktop", scopes `repo`, `read:org` and `read:user`.
2. **The hub listens on no network for a sign-in.** It asks the
   service for the codes, the page shows the owner the code and opens
   the service's page in the system's browser, and the hub asks the
   service for the token at the pace the service sets, until the owner
   approves, refuses or the codes expire. It follows no redirect from
   the service's endpoints, so a device code or a refresh token goes
   to them alone.
3. **A refresh token is kept in the keyring beside the access token,**
   and nowhere else. A provider's connector whose server refuses its
   token is refreshed once, one refresh at a time, and the call made
   again. Where no refresh token is kept, or the service no longer
   accepts it, the connector needs signing in again. Signing in to a
   provider whose connector is kept puts the new tokens in its keyring
   entries, so it keeps its identifier and the bots given it.
4. **The code is `garam-desktop/internal/connectors/oauth/`,** beside
   `mcp/` and `keyring/`. It implements an interface of `connectors/`
   the way `mcp/` does.

Rejected:

- **Authorization code with PKCE and a loopback redirect,** decision
  16's form. GitHub's exchange still wants a secret, and an app on the
  owner's computer can keep none. It also needs a listener on the
  owner's computer and a `state` to check.
- **Shipping a client secret in the app.** Anyone can read a secret
  the app carries, so it would protect nothing.
- **A GitHub App** with finer permissions. That is the organization's
  path
  ([bot ADR 0038](../../../bot/docs/architecture/adr/0038-garam-brokers-external-apps-through-one-official-app-per-service-scopes-in-garam-iam-and-short-narrowed-tokens.md)),
  and it has to be installed on each organization before use.
- **Refreshing a token before it expires, by its expiry kept in
  `hub.db`.** A refused call says when a refresh is needed without the
  hub keeping a clock for each token. It costs one refused request
  every 8 hours.

## What it supersedes

| Decision | Now |
|---|---|
| ADR-0219 decision 16, "authorization code with PKCE, in the system's browser" | **Superseded in part:** a service with a device flow is signed in to with it (decision 1). The code is entered in the system's browser. A service that offers only the code flow stays decision 16's, and is not built. |
| ADR-0219 decision 1, "it listens on no network, but for the redirect of a connector's sign-in" | **Superseded in part** for a provider signed in to with the device flow: no listener at all (decision 2) |
| `desktop-hub.md` §Open questions, "Who registers the OAuth clients the app ships" | Answered: the garamsh organization, one public client for each service |

## Consequences

- A sign-in is a code the owner types at the service rather than one
  click, and the service's page can say that the app asks for access.
- The scopes are asked for at sign-in and are as wide as GitHub's
  OAuth scopes are: `repo` reaches every repository the owner reaches.
  Narrower access is the GitHub App path.
- A connector added by hand stays a token the owner gives: it has no
  refresh token, and a refused token means adding it again.
- Registering a client for another service is a person's step at that
  service, with the garamsh organization's account.
- Members of an organization on Copilot Business or Enterprise reach
  GitHub's MCP server only where its "MCP servers in Copilot" policy is
  on, and a tool behind a paid feature needs that subscription.

## Signs the decision was wrong

- A service the owners need offers no device flow, so decision 16's
  code flow has to be built anyway.
- GitHub stops accepting OAuth App tokens at its MCP server, or ends
  the device flow for OAuth Apps.
- Owners sign in again often because GitHub took a refresh token back
  that a refresh had not used.
