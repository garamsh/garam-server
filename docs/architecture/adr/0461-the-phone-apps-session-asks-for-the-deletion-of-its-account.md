# ADR 0461: The phone app's session asks for the deletion of its account

> Status: accepted
> Date: 2026-12-28

## Context

garam ADR-0420 decision 2 takes the request for a deletion from a
browser session alone and refuses a CLI's and a desktop's. The phone app
signs a person in from its own screens
([ADR-0452](./0452-the-phone-app-signs-a-person-in-from-its-own-screens.md)),
and an app that makes accounts has to delete them inside itself (App
Store Review Guideline 5.1.1(v)). Sending the person to the web's screen
does not do that.

## Decision

This amends decision 2 of garam ADR-0420 and nothing else in it.

- `GET`, `PUT` and `DELETE /v1/me/deletion` take a browser session, or a
  device session of a client registered `inApp`: the phone app's. A
  CLI's session, a desktop's and every bot's and app's token are refused
  as before. A web client's session is a browser session and is taken as
  it was.
- The ten minutes are counted from when the person signed in. A device
  session keeps that time, and refreshing its tokens does not move it.
  The app answers `sign_in_again` by signing the person in again where
  they are, and asks only when the account that signed in is the one
  that was signed in before.
- The request, the seven days, taking it back, the last owner's refusal
  and the record are the web's, by the same route and handler. What the
  app asked for the web takes back, and the other way about.
- The request ends the app's session with every other. Where the app
  gets no answer to it, or is answered 401, it does not say the request
  failed: the server may hold it already. It has the person sign in
  again, reads the deletion and shows what stands.
- Once the server has shown the deletion asked for, by its answer or by
  that read, and not before, the app erases what it holds for that
  account, as signing out does: the session's tokens and key, the stored conversations, the
  push registration and the keys of remote connection. Keeping the
  account is a new sign-in.
- Taking the deletion back keeps the device session it is taken back
  with, and ends every other device's as before, so the phone that keeps
  the account stays signed in. The token by which a phone that signed in
  before is known stays: it holds nothing of the account's. The server
  erases nothing of the account in the seven days.

## Consequences

- A session of an account being deleted is not refreshed, so the app's
  screen for it lasts as long as one access token, and asks for a
  sign-in after.
- The `inApp` mark names a client and does not prove which program
  holds it: whoever has a person's password can sign in as the app does.
  They could sign in as a browser does, so this opens nothing to them
  that the password did not.
- A person who keeps their account approves the phone again for remote
  connection.

## Signs the decision was wrong

Another client is registered `inApp` that should not delete accounts, or
people who keep an account say they lost what the phone held.
