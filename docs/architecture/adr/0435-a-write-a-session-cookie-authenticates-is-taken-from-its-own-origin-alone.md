# ADR 0435: A write a session cookie authenticates is taken from its own origin alone

> Status: accepted, built
> Date: 2026-12-27

## Context

A browser attaches a cookie to a request whichever page made it, within
what `SameSite` allows, and `SameSite=Lax` counts every host under one
registrable domain as one site. The cookie says who the person is and
not that their own page asked.

## Decision

1. **Same origin for every write.** A request of an unsafe method that
   the session cookie authenticates is refused unless it came from the
   origin it asks. The refusal is 403 with the reason `other_site`.
2. **One place.** `net/http`'s `CrossOriginProtection` wraps the whole
   listener of `serve api`, so a route is held by being added.
3. **What is left out reads no cookie.** A request with an
   `Authorization` header is read by it alone (ADR-0120). Apple's
   form-post callback, the mail service's events, a webhook and the
   token endpoint are posted to by senders elsewhere. So is the start of
   a sign-in, posted by a page that sends no referrer, which makes a
   browser without `Sec-Fetch-Site` send `Origin: null`.
4. **A browser without `Sec-Fetch-Site`** is judged by `Origin` against
   the host it asked. Behind a web app's `/api/*` rewrite (ADR-0009) the
   rewrite replaces `Host` and names the asked host in
   `X-Forwarded-Host`, which is read in its place. A page of another
   origin cannot set that header without a preflight, and the listener
   answers none. No address is configured as trusted.
5. **A port preview is held the same way** (ADR-0343): its cookie's
   writes and its WebSocket upgrades are taken from the preview host
   itself.
6. **A web app's route handler checks for itself.** The call it makes
   to the platform from the server carries none of what says where the
   browser's request came from.
7. **The protocol's redirects stay.** A `GET` that completes a sign-in,
   an authorization or an app connection arrives from another site by
   design and is held by its own `state`.

## Rejected alternatives

- **A check on each route.** A new route starts without it.
- **Trusted origins from the public addresses.** The web apps are one
  site and two origins, and trusting one would let its pages write at
  the other.
- **A token in each form.** Every client would have to carry it, and the
  browser already says where a request came from.

## Consequences

- A page of another origin cannot use a person's session to write, a
  sibling host of the same site included.
- A proxy in front of `serve api` has to pass `Sec-Fetch-Site` and
  `Origin`, and name the asked host in `X-Forwarded-Host` where it
  replaces `Host`.

## Signs the decision was wrong

- A web app's own writes are refused behind a proxy a deployment runs.

## Errata

- Decision 5, "its cookie's writes and its WebSocket upgrades are taken
  from the preview host itself", took it that every WebSocket of a
  preview is opened by a page of that preview. It was wrong when
  written: the console draws a bot's screen itself and opens the screen
  port's WebSocket from the console's origin. The preview host therefore
  takes one request of another origin: a WebSocket to `/websockify` on
  the screen port (6080) whose `Origin` is the console's, read from the
  console's registered redirect URI (`GARAM_IDENTITY_CLIENTS`). Writes,
  other paths, other ports and every other origin, another preview host
  among them, are refused as decision 5 says.
