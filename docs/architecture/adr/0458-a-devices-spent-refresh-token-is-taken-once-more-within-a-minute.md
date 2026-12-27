# ADR 0458: A device's spent refresh token is taken once more within a minute

> Status: accepted
> Date: 2026-12-28

## Context

A device's refresh replaces both tokens in one write (ADR-0370). Where the
answer to it is lost on the way, the device holds only the token the
server has already spent: its next refresh is `invalid_grant`, and the
person is signed out for no reason they can see. A phone loses answers
often: it changes network, or its app is put to sleep in mid-request.

## Decision

The session row keeps the refresh token its last refresh spent, for one
minute. `RefreshDevice` takes that token once more, with everything else
a refresh asks: the same key, the same client, a live session. It answers
a new pair, and the pair of the lost answer dies.

It is taken only while the next refresh token is unspent: spending that
one moves the kept token past the older. A token so taken is not kept
again, so one refresh token buys a pair at most twice.

It is every key-bound session of a native client, the desktop's as the
phone's. The CLI's refresh of a session no key is bound to is unchanged.

## Consequences

- Two refreshes of one token sent at once both answer, and only the later
  answer's pair lives. Both hold the device's key.
- A first request that arrives after its retry was answered is itself a
  retry, and kills the pair the device holds: the next refresh signs it
  out. A client that gives up on a request aborts it, which narrows this
  to a request already past its connection.
- The retry is open only to who holds the device's key, which ADR-0370
  already asks of every refresh.
- A session that last refreshed before this shipped keeps no spent token.
- "Unspent" is read from the refresh token alone: garam does not record
  whether an access token was presented.
