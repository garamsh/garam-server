# ADR 0208: A platform app's public keys are read from the JWKS URL it publishes, and the keys file stays for an app with none

> Status: accepted
> Date: 2026-12-05

## Context

A platform app proves its installations by a key whose public half
reaches garam in a file an operator places by hand
([ADR-0129](./0129-cowork-acts-in-each-organization-as-a-principal-the-platform-issues-with-it-proving-one-deployment-key.md)).
Once cowork and codehub sign in Transit (#2061), each rotation of a
Transit key would be another hand edit. Neither serves its keys yet, so
the file cannot be removed at once. The alternatives were that garam
reads each app's key from Transit, which ties garam to where an app
keeps its private key, and that an app pushes its keys to garam, which
needs a credential for the push.

## Decision

garam reads a platform app's public keys from a JSON Web Key Set at an
https URL the deployment names for the app's slug; a slug with no URL is
read from the keys file. What is admitted from a set, and how long a set
is held, is stated in
[deployment-contract.md](../deployment-contract.md) §The identity issuer
is off until it is named.

## Consequences

- An app rotates its key by publishing it, with no change at garam.
- Whoever answers the URL, and every authority in garam's system roots,
  can decide what authenticates the app. The URL's certificate is
  verified against those roots only; a setting naming a private CA is a
  later addition.
- Removing a key is no longer immediate for an app read from a URL: it
  takes until the held set is asked for again, and a URL that fails
  leaves the last set admitted until it answers or garam restarts.
- A slug named for a URL never falls back to the file, so a key left in
  the file does not stay usable beside the published ones.
- The `kid` of a published key is the one the app gives it, where the
  file's is the key's RFC 7638 thumbprint.

## Signs the decision was wrong

- A compromised key has to be refused sooner than the cache allows, and
  restarting `serve machine` is how it is done.
- A deployment cannot use a URL because its certificate is from a
  private authority.
- An app's outage at its JWKS URL, met by a garam restart, stops its
  installations authenticating.
