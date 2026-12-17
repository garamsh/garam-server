# ADR 0335: an organization's plugin registries are read with a credential it sets per host, sealed under a key of their own and kept apart per organization

> Status: accepted
> Date: 2026-12-17

garamsh/garam-server#29, the platform side of garam#3002. garam-server's
own sequence after
[ADR-0333](./0333-garam-server-is-the-private-repository-of-what-runs-on-our-servers-and-takes-garam-by-pinned-version.md)
and
[ADR-0334](./0334-garams-issuer-is-a-standard-oidc-issuer-whose-tokens-name-sub-org-and-aud-and-whose-key-is-replaced-with-two-published.md).

## Context

- **Plugins are read anonymously.** `internal/botplugin` lists a
  repository's versions and resolves a bot's plugin tag to a digest
  through `lib/pluginregistry`, which takes a credential per registry
  host (`Options.Credential`) but was given none. A repository an
  organization added in a private registry answers 401, and the
  listing and the save of the bot both answer 503.
- **One client served every organization.** The service held one
  registry client, whose token cache (`auth.Cache`) is keyed by host and
  scope, and one listing cache keyed by repository. A credential given
  to that client would earn a token that answered the next
  organization's read of the same repository, and a listing read with
  it would be answered to anyone who asked for that repository.
- **The platform already seals.** `internal/ca`'s `Sealer` seals with
  AES-256-GCM under a key-encryption key the process holds as a file
  (ADR-0015, ADR-0016, ADR-0104), bound to the row it belongs to. Its
  one key is `GARAM_CA_KEY_FILE`, which only `serve machine` holds,
  for the message signing keys. A model key is sealed to the cluster's
  gateway and garam cannot open it (ADR-0307); a registry credential
  must be opened by `serve api`, which reads the registry.
- **mvmd pulls the layers.** A cluster's mvmd fetches a pinned
  plugin's layers itself, with credentials of its own; that is mvmd's
  and outside this decision.

## Decision

1. **An organization sets one credential per registry host**: a user
   name and a password, or a token a registry takes as the password,
   for a host as a plugin reference names it, in lower case with its
   port (`ghcr.io`, `registry.example.com:5000`). The browser API's
   `putPluginRegistryCredential` and `deletePluginRegistryCredential`
   take `iam:org.update`; `listPluginRegistryCredentials` takes
   `iam:org.read` and answers each host with a credential and each host
   the organization's repositories name, with `set`. No answer, error
   or log carries a credential, sealed or not, nor its user name; a
   refusal quotes nothing entered.
2. **Sealed at rest under a key of its own.** The credential is sealed
   at once with `internal/ca`'s AES-256-GCM `Sealer` under the key
   `GARAM_PLUGIN_REGISTRY_CREDENTIAL_KEY_FILE` names, read by
   `serve api` as every key file is (owner-only, hex). It is never
   `GARAM_CA_KEY_FILE`: the browser-facing process gains no key that
   opens the message signing keys. The sealed bytes are bound to
   `plugin-registry-credential`, the organization's GRN and the host,
   so a row's bytes copied to another organization or host do not
   open. `plugin_registry_credentials` (migration 000148) keeps only the
   sealed bytes, and its rows go with their organization. Unset, a
   credential is refused 503 and every registry is read anonymously; a
   host a credential is already set for is refused rather than read
   around it.
3. **Each organization reads through its own client and cache.** The
   service holds a reader per organization: a `pluginregistry.Registry`
   whose `Credential` answers that organization's credential for the
   host it is set for, opened when the registry asks, and the empty
   credential for any other host, and a listing cache of its own. The
   organization is the cache's key, so neither a token nor a listing one
   organization's credential earned answers another's read. A
   credential is sent to its own host's registry: the client sends it
   to the token realm that registry names, as every registry client
   does, and Go's HTTP client drops it on a redirect to another host.
4. **A change takes effect on the next read, in every replica.** Each
   read loads the organization's sealed credentials and makes its
   reader anew where they differ from those it was made with, dropping
   the tokens and listings of the old. A removed credential reads
   nothing more, and its last listing is not answered stale.
5. **A bot's plugin tags resolve as its organization.**
   `bot.PluginResolver` takes the organization of the place the bot is
   declared on, so `Declare` and `putBotPlugins` pin a private
   repository's tag with that organization's credential.

## Consequences

- An organization adds a repository in a private registry, sets the
  host's credential, and lists its versions and pins its tags like any
  other.
- Each organization that reads plugins holds a registry client and a
  cache in memory, and each read costs one query of its credentials.
- A deployment that offers private registries provisions one more key
  file for `serve api`; the chart mounts it from a Secret where
  `api.pluginRegistryCredentialKey.secretName` names one.
- Replacing that key leaves every stored credential unopenable: each
  organization sets its credentials again.
- The address restriction of a registry read (garam#3002's SSRF
  follow-up) applies as before: a credential is sent only where the
  organization named a host.

## Signs the decision was wrong

- Organizations need a credential per repository rather than per host,
  as two teams with one registry and different permissions would.
- The per-organization readers hold enough memory that they need an
  eviction, or the query per read shows in the API's latency.
- A registry needs a credential type other than basic authentication
  or a token as the password, such as a cloud provider's short-lived
  identity, which this setting cannot hold.
