# ADR 0451: The phone app signs in through the issuer at an address of its own scheme, and the person confirms each time

> Status: accepted
> Date: 2026-12-27

## Context

The phone app signs a person in as a native client of the issuer (garam
ADR-0340). A phone app has no loopback port it can rely on while the
browser is in front, so its code comes back either to an https address
the app is verified for or to a scheme the app claims for itself. The
first ties the app to one deployment's site, and the app signs in to
whichever deployment a person runs. A scheme of its own works with every
deployment, but a phone lets more than one app claim one scheme, and
PKCE and DPoP do not tell them apart: each protects the app that started
a sign-in, and another app can start its own.

## Decision

The client `mobile` is native and returns to
`sh.garam.mobile:/oauth/callback`. A native client's request to an
address off the loopback is answered with a code only after the person
says yes, on a page of the site, to that one request.

- A native client registers an https address, a loopback http one, or
  one of its own scheme: the scheme holds a `.`, and the address has a
  path and no authority or query. It is matched byte for byte, and a
  deployment adds one by registration values alone.
- Such a request needs `state` beside the S256 challenge.
- A signed-in browser is sent to `/oauth/confirm` with a one-time value
  bound to its sign-in and to the whole request, kept ten minutes. The
  answer is a form posted to `POST /oauth/authorize` from the site's own
  origin, naming the account the page showed. An answer for another
  account than the signed-in one asks again.
- It is asked every time. Nothing remembers a yes, and `prompt=none` is
  answered `interaction_required`.
- The page names the account, warns a person who did not start the
  sign-in, gives no control the first focus and is sent to nothing as a
  referrer.
- A loopback client is answered as before.

## Consequences

- Signing in on a phone takes one press more than on the desktop.
- What remains: an app on the phone that claims the scheme can start a
  sign-in of its own, and a person who says yes on the page signs that
  app in. The page is the guard against it.
- The site's forms may also end on `sh.garam.mobile:`, beside ADR-0446's
  list. An https address registered for a native client needs its origin
  there too.
- The confirmation is kept in the table of authorization codes under a
  name of its own, so neither is spent as the other and no migration is
  owed.
- Before the phone app is first released, Android moves to an App Link,
  by a decision of its own.

## Signs the decision was wrong

- An app other than garam's is found claiming the scheme.
- People say yes to the page for sign-ins they did not start.
