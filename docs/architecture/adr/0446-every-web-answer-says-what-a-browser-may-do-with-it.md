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
- The console connects to any `https:` address. A browser calls an
  operator's control service itself, an administrator registers its
  address while the app runs, and a document keeps the policy it was
  loaded with as the console moves between screens, so none can be named.
- A published page (`/p/[token]`) is a document with no script, written
  by a route handler rather than rendered by the app.
- An export address takes the export's own policy, which runs and loads
  nothing and sandboxes the document. The proxy puts it there, since its
  header is the one that reaches the browser.
- A file the proxy does not run on still says no page may frame it, and
  `nosniff`: an address of none among those files answers a page.
- The site's forms may end on `http://127.0.0.1` at any port. A browser
  holds every redirect of a form to `form-action`, and a provider's
  button can be sent through, with no screen between, to the desktop app,
  which listens on a loopback port of its own (garam ADR-0340).
- A test holds each policy as a whole string, and names every route
  handler, so one that answers HTML is given a policy when it is added.
- An address that is itself a secret is sent to no other page as a
  referrer.
- A violation is reported to no server. The browser suites fail on one.

## Consequences

- A screen that needs a new source names it in the policy.
- A page must be rendered per request to carry its nonce.
- Where a deployment is served over plain HTTP, as a local stack is, the
  router's fetch of the other origin it is about to leave for is refused.
  The other origin's CORS would refuse it too, and the browser loads the
  address as a page either way.
- A picture pasted into a canvas by an outside address is not fetched,
  and a canvas embeds only the services the policy frames.
- A canvas saved as SVG carries its fonts whole: cutting them down
  evaluates a string as code, so the file is larger.

## Signs the decision was wrong

- Sources are added by wildcard to make screens work.
