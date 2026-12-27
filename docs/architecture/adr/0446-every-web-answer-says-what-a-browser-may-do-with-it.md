# ADR 0446: Every web answer says what a browser may do with it

> Status: accepted
> Date: 2026-12-27

## Context

A console or site page draws what people and bots wrote. A browser runs,
loads, frames and posts whatever a page asks unless the answer says
otherwise.

## Decision

- Each app's `src/proxy.ts` puts a `Content-Security-Policy`,
  `X-Content-Type-Options: nosniff`, a `Referrer-Policy`, a
  `Permissions-Policy` and `Strict-Transport-Security` on every answer
  but the API's. The app says the last one, since the chart renders no
  gateway that could; it names no `includeSubDomains` and no `preload`.
- A script runs where it is the app's own file, carries the request's
  nonce, or is the theme script, named by its hash. No published build
  allows `'unsafe-inline'` or `'unsafe-eval'` for scripts.
- Every other source is one the code uses, and no page is framed.
- A published page (`/p/[token]`) is a document with no script, written
  by a route handler rather than rendered by the app.
- An address that is itself a secret is sent to no other page as a
  referrer.
- A violation is reported to no server. The browser suites fail on one.

## Consequences

- A screen that needs a new source names it in the policy.
- A page must be rendered per request to carry its nonce.
- A picture pasted into a canvas by an outside address is not fetched,
  and a canvas embeds only the services the policy frames.
- A canvas saved as SVG carries its fonts whole: cutting them down
  evaluates a string as code, so the file is larger.

## Signs the decision was wrong

- Sources are added by wildcard to make screens work.
