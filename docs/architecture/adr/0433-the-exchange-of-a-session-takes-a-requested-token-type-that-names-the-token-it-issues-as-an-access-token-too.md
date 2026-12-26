# ADR 0433: The exchange of a session takes a `requested_token_type` that names the access token too

> Status: accepted; supersedes
> [ADR-0141](./0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)
> in part, §3 "Requested type"; built
> Date: 2026-12-27

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

## Context

- ADR-0141 §3 takes `requested_token_type` as the JWT type or absent,
  and answers `issued_token_type` as the access-token URN.
- A client that asks for the type the answer names,
  `urn:ietf:params:oauth:token-type:access_token`, is refused. RFC 8693
  leaves the parameter optional and lets a client name that type.

## Decision

The exchange of a session on the browser-facing listener takes
`requested_token_type` absent,
`urn:ietf:params:oauth:token-type:access_token` or
`urn:ietf:params:oauth:token-type:jwt`: the token it issues is a JWT
and is the access token. Every other value is refused 400 as before,
and the answer is unchanged. The exchanges on the machine listener keep
the values their own decisions give.

## Consequences

- Either name asks for the same token, so a client learns nothing from
  which one was taken.
