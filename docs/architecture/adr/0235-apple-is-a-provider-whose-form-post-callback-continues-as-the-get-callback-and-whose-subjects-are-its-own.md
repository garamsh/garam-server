# ADR 0235: Apple is a provider whose form-post callback continues as the GET callback, and whose subjects are its own

> Status: accepted
> Date: 2026-12-12

Drafted for #2515, which reserves no number; the PM assigned 0235,
as 0232 to 0234 are held by #2566, #2567 and #2572.

## Context

- **What is built.** A `Provider` runs the authorization-code flow with
  PKCE, and Google's is the one implementation. Starting a login sets
  the state and the PKCE verifier in host-only `SameSite=Lax` cookies
  and records the state server-side; the `GET` callback compares the
  query's state to the cookie's, exchanges the code with the verifier,
  creates the user on a first sign-in, and spends the state
  ([ADR-0028](./0028-oauth-state-is-a-server-side-record.md)). A
  provider's subject becomes the user's GRN identifier, and `local-`
  is reserved for password accounts
  ([ADR-0041](./0041-a-password-is-garams-own-credential-verified-by-argon2id.md)).
- **What the first release asks** (#2481, #2515). Sign in with Apple
  beside Google, on the site first.
- **How Apple differs.** Its client secret is not a fixed string but
  an ES256 JWT the client signs with the team's private key (a `.p8`
  file), naming the team, the key and the Services ID. Asking for the
  `name` or `email` scope requires `response_mode=form_post`, so the
  callback is a cross-site `POST` from appleid.apple.com, and a
  `SameSite=Lax` cookie is not sent on one. The person's name arrives
  only in that post, in an unsigned `user` field, and only on the first
  authorization; the ID token never carries it. A person may hide
  their address behind one at `privaterelay.appleid.com`. Apple's
  subject is a team-scoped string of a form Apple does not promise
  (`000000.<hex>.0000` today), with dots, which a GRN segment refuses.

## Decision

1. **Apple is a `Provider`** (`platform/internal/authn/apple.go`),
   registered when `APPLE_CLIENT_ID`, `APPLE_TEAM_ID`, `APPLE_KEY_ID`
   and `APPLE_PRIVATE_KEY_FILE` are all set and absent when none is;
   part of them refuses the start. The key is read under the key file
   rule ([ADR-0015](./0015-operator-identity.md))
   and parsed at start, so a key that cannot sign stops the process
   rather than the first sign-in, and no error names its bytes. A
   deployment delivers it as a file: the chart copies a Secret's key
   into an owner-only file the way it copies the policy signing key.
2. **Each exchange signs its own client secret**: ES256 under the key's
   ID, the team as issuer, the Services ID as subject, the issuer as
   audience, alive five minutes.
3. **The ID token is verified against the issuer's published keys** —
   signature, issuer, audience (the Services ID) and expiry, as
   Google's — **and a nonce.** The nonce is derived from the flow's
   PKCE verifier (SHA-256 under a label of its own), so it is held
   where the verifier already is, in the login's cookie, and needs no
   store; a token issued for one flow does not complete another.
4. **A form-post callback continues as the `GET` callback.**
   `POST /auth/callback/{provider}` decides nothing: for a provider
   that answers by form post it answers `303` to the same URL with
   `code` and `state` as the query. The browser follows it as a
   top-level `GET`, which `SameSite=Lax` cookies are sent on, and the
   `GET` callback checks the state and the verifier exactly as for any
   provider. The `Location` is a query alone, so the path the browser
   posted to is kept whatever prefix a proxy in front of the api adds.
   A provider that does not answer by form post answers 404 there.
5. **The posted name travels in a cookie, bound to the state.** It is
   cleaned, bounded to 64 characters, and set as a host-only
   `SameSite=Lax` cookie holding the state and the name; the `GET`
   callback uses it only where the state matches, and expires it. Every
   post sets or expires it, so a name planted earlier never outlives
   the next sign-in. It names a new account and decides nothing else.
   Without it the nickname is the ID token's address, unless that is a
   private relay address, which names nobody, and the subject then.
6. **Apple's subjects are its own.** The identifier is `apple-` and 128
   bits of the SHA-256 of Apple's subject, in hex, which fits a GRN
   segment whatever form Apple's subject takes. A subject under
   `apple-` asserted by any other provider is refused, as is a subject
   outside it asserted by Apple, beside the refusal of `local-` from
   any provider.

## Alternatives rejected

- **The state and verifier cookies as `SameSite=None`.** The post would
  carry them, but so would every cross-site request, and the login's
  binding to the browser that started it would rest on a cookie any
  site can make the browser send.
- **The verifier stored with the state row, the post completing the
  sign-in itself.** The post would then need nothing from the browser,
  which is the defect: a code and state captured from one person's
  flow, posted from another site into another browser, would sign that
  browser in as the first person. The cookie comparison on the `GET`
  is what refuses it.
- **The name in the redirect's query.** It would reach access logs and
  browser history, where a person's name has no business.
- **Apple's subject with dots mapped to hyphens.** Readable, and
  injective only for the form Apple uses today; a subject of any other
  form would be refused, locking its person out. The hash takes any.
- **A nonce store of its own.** It would be a second record per login
  holding nothing the verifier cookie does not already pin.

## Consequences

- The name Apple sends once is lost if that first callback fails
  before the account is created: a later authorization does not send
  it, and the account is named by address or subject instead. The
  person can rename it.
- An Apple account's GRN does not show Apple's subject; support reads
  it by hashing the subject Apple reports.
- Apple's Services ID, team, key and return URL are the owner's to
  register; none is in the repository, and the chart's CI values are
  shaped identifiers of no real team.
- Apple returns only to an https URL on a registered domain, so the
  local stack leaves Apple off.

## Signs the decision was wrong

- A browser that does not send `SameSite=Lax` cookies on the `GET` a
  cross-site `POST` redirects to: every Apple sign-in in it fails at
  the state check.
- Apple refusing a token request that carries `code_verifier`, or an ID
  token without the nonce sent.
