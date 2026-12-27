# ADR 0452: The phone app signs a person in from its own screens, and only our registered client may

> Status: accepted
> Date: 2026-12-27

## Context

Signing in through the issuer (garam ADR-0340) opens the browser. In the
phone app that is a second set of screens, a confirmation on the way back
(a phone lets any app claim a scheme), and passwords and providers the
person has to leave the app for. The app is garam's own, so it can hold
the screens itself, if what makes the web's sign-in safe is the same code
and not a copy of it.

## Decision

`POST /v1/auth/app/session` verifies one credential and answers the tokens
of a device session, as a native client's code redemption does (ADR-0370).
No redirect, code or PKCE is in it, and no cookie is read or made.

- A client signs in here only where its registration says `inApp`, which
  is off by default and for native clients alone. Such a client needs no
  redirect URI. The chart registers `mobile` so. Every other client is
  refused before its credential is read.
- The request carries a DPoP proof with the server's nonce, and the
  session is bound to its key. A request carrying `Origin` or any
  `Sec-Fetch-*` header is refused, so no page of any site signs in here.
- The credential is one of a password, a new account's username and
  password, a mailed code, or a Google or Apple ID token. Attempt limits,
  lockouts, account creation, erasing accounts and the audit are the
  web's own functions and counts; the web's known-browser value is
  answered and taken as `known` in the body.
- A password opens a session only while it is the one checked, and a code
  is spent, the password replaced, other sessions ended and the device
  session made in one transaction, as on the web.
- An ID token is taken for its signature, issuer, expiry, one audience of
  those configured, and the nonce
  `BASE64URL(SHA-256("garam-app-sign-in" || 0x00 || provider || 0x00 ||
  thumbprint))`, so a token taken from one phone opens nothing with
  another's key. The account is found by the same provider and subject as
  the web's callback, and a new one needs the age confirmed.
- A provider is offered only where the web signs in with it, and the app's
  own client ids are named beside it: `GOOGLE_APP_CLIENT_IDS` beside
  `GOOGLE_CLIENT_ID`, and `APPLE_APP_CLIENT_ID`, the iPhone app's bundle
  id. A token's audience is never the web's Apple Services ID.
- The site serves `apple-app-site-association` and `assetlinks.json` from
  who the deployment says signs the app, so the phone offers the site's
  saved passwords.

## Consequences

- The app is a public client: nothing proves a request comes from it. The
  `inApp` mark keeps other registered clients out, not another program
  that says it is ours. The attempt limits and the web's other bounds are
  what protect an account and the sign-up. Apple's App Attest and Google's
  Play Integrity are later candidates, not taken now.
- The person types a password into the app, and the app holds it for the
  one request.
- Apple's bundle id and Services ID have to be grouped under one primary
  App ID, or Apple gives the two different subjects and one person becomes
  two accounts.
- Closing an account and reading that it is closing take a browser's
  session (ADR-0420); the app's session does not reach them yet.

## Signs the decision was wrong

- Programs that are not garam's app are found signing in here at a rate
  the attempt limits do not hold.
- A person who signed in with a provider on the web gets a second account
  from the app.
