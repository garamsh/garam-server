# ADR 0460: The chat with a PC's bots is served by a server of its own, and its session is a kind that only the remote routes read

> Status: superseded by ADR-0468
> Date: 2026-12-28

## Context

- garam ADR-0457 decides that an approved browser talks with the bots of
  its owner's PC from an origin apart from the console's (decision 14),
  whose pages are static files with no script inside them (decision
  15), whose session reaches the routes of that channel and no other,
  and which a sign-out on another screen reaches with a value given for
  one use (decision 7). It leaves how to build that to this repository.
- A session here has a kind, `browser` or `cli`, and no scope. Each
  handler reads it itself; so do the issuer's token exchange and
  userinfo. A token sent as a cookie is as good as a bearer.
- The console and the site are Next.js servers whose pages carry inline
  scripts under a nonce.
- A trigger releases a browser's leaving when a live session is deleted,
  and not when a lapsed one is pruned (ADR-0449).

## Decision

1. **A session of the chat is a third kind, `chat`,** which the session
   store's ordinary read does not return. A handler reads one only by a
   second read that names it, and three do: the routes of a person's
   devices, `GET /v1/me` and `POST /v1/auth/logout`. Every other reader,
   one added later with it, refuses the session without knowing of it.
2. **The client that opens it is of a new kind, `chat`,** in
   `GARAM_IDENTITY_CLIENTS`: the flow of a `web` client, whose session is
   of kind `chat`. It is one more session of the sign-in, so it ends and
   lapses with the site's. A chat server is refused at start where
   `SESSION_TTL` is 30 days or more.
3. **A device of the kind `browser` is claimed by a `chat` session
   alone, and a `chat` session claims no other kind.** A script in the
   console then cannot act as the browser.
4. **The origin is served by `garam chat`,** a subcommand of the platform
   with no database, deployed apart. It serves the built files, signs in
   as the client, and forwards to the API the routes of decision 1 with
   those under `/v1/remote/leavings`, and no other.
   - Its cookie is `__Host-garam_chat`, which it turns into a bearer, so
     the API reads no new cookie.
   - It refuses a call to the API unless the browser says it comes from
     this origin, by `Sec-Fetch-Site` or `Origin`, reads too. It answers
     no CORS request.
   - Every answer carries one policy that allows nothing by default:
     scripts, styles, pictures, fonts and calls of the origin alone,
     Trusted Types for scripts, no worker, frame, form or base address;
     with `Cross-Origin-Opener-Policy` and `Cross-Origin-Resource-Policy`
     `same-origin`, `Integrity-Policy` for scripts, `nosniff`, no
     referrer and HSTS. A test fails on a policy that allows more.
5. **The pages are a static build of their own,** `chat-web/`, which
   draws with `lib/design/` and takes `lib/remote-ts/` by a commit of
   garam. Each script of the build carries its `integrity`.
6. **A sign-out elsewhere passes through the origin.** Before the console
   or the site signs out, it asks for a value. Where the sign-in has a
   `chat` session, the API keeps the hash of a new value beside the hash
   of that session's token for a minute and answers the origin's
   sign-out address with the value. After the sign-out the browser is
   sent there, and the chat server spends the value with the cookie it
   holds. Only a value made for that cookie's session makes it answer
   `Clear-Site-Data` for `storage` alone and expire its cookie by
   `Set-Cookie`; any other request deletes nothing.
   - It then sends the browser to the sign-in address it is configured
     with, and to no address a request gave.
   - The sign-out at the console or the site is done before the browser
     is sent, so a chat server that does not answer holds nothing open.
     The keys left in the browser are then deleted when the chat is next
     opened, by the rules of ADR-0457.
7. **The hashes of each release are published and compared daily.** The
   release builds the files twice, refuses a difference, and attaches
   the list of their SHA-256 to the GitHub release. A daily run reads
   the deployed origin and fails where what is served is no release's
   list. It is a GitHub Actions run of this repository, and the PM reads
   its failure as one on `dev`.
8. **None of it is rendered unless it is asked for.** The chart's chat
   server is off at first, needs `api.remoteDevices`, and has no address
   of its own to fall back on.

## Alternatives

- **The console's server on a second hostname.** Its pages have inline
  scripts and its proxy forwards every route, so what the origin may not
  do would be a list of exceptions.
- **A scope column and a list of allowed routes.** A route added later is
  allowed or refused by whoever remembers the list.
- **The API serving the files and reading the cookie.** The pages would
  then be on the listener that answers every route, and the cookie would
  need a security scheme in the public specification.
- **Sign-out by the trigger alone.** It releases the leaving, and leaves
  the keys and the copy in the browser until the page is opened.

## Consequences

- One more deployment, image and hostname for who turns it on.
- `Clear-Site-Data` names no `cookies`: it would clear those of the
  whole registrable domain, and so end the sign-ins of every other
  service under it.
- The specification in garam gains the operation that gives the value
  and the one that spends it.

## Signs the decision was wrong

- A screen of the chat needs a route outside the devices'.
- A second origin wants the same server.
