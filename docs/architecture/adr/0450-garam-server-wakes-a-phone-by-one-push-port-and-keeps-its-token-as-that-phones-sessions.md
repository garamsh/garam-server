# ADR 0450: A phone is woken through one push port, by a token that is its own session's

> Status: accepted
> Date: 2026-12-27

## Context

ADR-0447 wakes a phone that holds no stream: a host asks for it, the push
says one fixed sentence, and Apple or Google carry it. What garam keeps
to reach a phone is a secret of that phone, and a push service can be
slow, gone or replaced by another.

## Decision

- garam keeps one push token to a phone, given, changed and taken away by
  the phone's own session. It reads nothing in it.
- The token goes when the device is removed or its session ends. A phone
  has no leaving, which is a browser's. A trigger deletes it, so that every
  way a session is ended is one.
- Every registration has a new mark. A push service's answer that it
  knows a token no longer deletes the registration it was asked about and
  no later one.
- A push service is behind one port, which answers that the push was
  taken, that the token is gone, that it takes none now or that it
  declines the push. Whether a phone is woken, how often and what is
  forgotten is decided before the port.
- What is asked within 30 seconds of a push is that push, a phone has 200
  pushes a day, and a phone with an open stream has none.
- A push is sent apart from the envelope that asked for it. What a process
  has no room for is dropped, and none is sent again.
- iOS is an alert with `mutable-content`. Android is a data message of
  high priority that is kept a day.
- A service's credential is a file the deployment names. Google's is a
  workload identity or a service account, as the configuration says, and
  no address in it is followed but an https one of `googleapis.com`; a
  subject token is read from a file alone. Apple is asked at one of its
  two addresses.

## Consequences

- A service without its configuration is off, and the server starts.
- A push that was dropped or declined is not heard of by the phone until
  it opens a stream. What it was told of waits in any case.
- A replacement of a push service is a new adapter, and neither what is
  kept nor the routes change.

## Signs the decision was wrong

- Phones miss what waits because a push was not sent again.
- A token outlives its phone's sign-in.
