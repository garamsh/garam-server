# ADR 0415: A password is tried a few times for one username from one client, and no client keeps another out

> Status: accepted, built; supersedes in part
> [ADR-0041](./0041-a-password-is-garams-own-credential-verified-by-argon2id.md)
> (§The rate bound is extended, because ADR-0030 does not reach here) and
> [ADR-0353](./0353-anyone-registers-a-password-account-and-joining-an-organization-stays-by-invitation.md)
> (decision 4, what one client is)
> Date: 2026-12-25

## Contents

- Context
- Decision
- Consequences
- Signs the decision was wrong
- Rejected alternatives

## Context

ADR-0041 records each password verification before anything is hashed,
for the deployment as a whole. It keyed by neither the username nor the
client's address, as a caller chooses both. ADR-0353 gave the api an
address that a client does not choose: the connection's peer, or what a
proxy the deployment lists wrote. A bound can be of a client since.
garam ADR-0421 (decisions 11 and 13) sets the numbers of a username.

## Decision

1. **A sign-in that failed holds a slot for ten minutes in six
   bounds.** One that succeeds gives its slot back at once.

   | Bound | Slots |
   | --- | --- |
   | One username from one client | 10 |
   | One username from one IPv6 /48 | 50 |
   | One username from everywhere | 500 |
   | One client, whatever the usernames | 100 |
   | One IPv6 /48 | 500 |
   | The deployment | 8192 |

   Past any of them the answer is `429 resource_exhausted`, nothing is
   hashed and no slot is taken. The numbers are in
   `platform/internal/authn/password_attempt_store.go`.
2. **The bound of a username alone is loose.** One client holds ten of
   its 500 slots at most and one IPv6 /48 fifty, as an attempt that is
   refused takes none, so nobody keeps a person out of their account
   from one place.
3. **The deployment's bound is the last resort.** It holds the cost of
   Argon2id where the callers have many addresses, at about 14
   computations a second.
4. **One client is an IPv4 address or the /64 of an IPv6 one,** for
   sign-ups too. A network hands a customer at least a /64, and every
   address in it is theirs to use. It may hand them a /56 or a /48, so a
   /48 has looser bounds of its own, five times a client's: 50 for one
   username, 500 for all sign-ins and 25 for sign-ups.
5. **A password change is counted apart from the sign-ins:** ten for the
   sign-in its session belongs to, and 100 for its account. A session a
   web client opens shares the tries of the sign-in it was opened from.
   A change fills no bound of the sign-ins, and what others type never
   stops one.
6. **An account that is not there is counted as one that is.** A row
   keeps hashes, of the username and of it with the client, as what is
   typed as a username may be a password.
7. **Attempts that arrive at once do not pass a bound together.** The
   bounds are read and the row is written under one lock of the
   database, across every replica, and so for sign-ups. They are read
   once without the lock before, which writes nothing, so a caller past
   a bound waits for nobody. An attempt waits for the lock two seconds
   at most, and is then answered 503 with `Retry-After`.
8. **A deployment tells its own proxies from the edge before them.** Its
   own (`GARAM_API_TRUSTED_PROXIES`) are addresses nobody else sends
   from, and any number of them is passed in `X-Forwarded-For`. An edge
   (`GARAM_API_EDGE_PROXIES`), such as a CDN, also carries what others
   send through it from its own addresses. One of its addresses is
   passed once, and the entry before it is the client whatever list
   holds it. The edge's list is empty by default.
9. **The site carries the visitor's chain of addresses on with a
   sign-in,** as ADR-0353 decision 4 has it with a registration.

## Consequences

- **A deployment lists its proxies before it runs this.** With none
  listed, the site's address is every visitor's: 100 failures in ten
  minutes, by anyone, refuse every password sign-in through the site.
- **People behind one address share its 100,** and ten wrong tries at
  one username refuse that username there. Another network, or Google
  and Apple sign-in, stays open.
- **Somebody who sends through the edge is one client by the edge's
  address they send from,** shared with others who do.
- **Many addresses still try one account,** 500 times in ten minutes
  between them. A password is at least the length ADR-0041 has it.
- **Fifty clients can hold a username at its bound,** the IPv6 ones from
  ten /48 at least, and its person then waits up to ten minutes to sign
  in with a password. A session they have goes on, and changes its
  password.
- **A caller with many IPv4 addresses can fill the deployment's bound**
  and refuse password sign-ins for up to ten minutes.
- **The columns are read by this api alone,** so an older one is put
  back before the migration is taken out.

## Signs the decision was wrong

- People in one office are refused while none of them guesses.
- A username meets its bound of 500 more than now and then.
- People are refused a sign-up whose network gives each phone a /64, so
  that many of them share the 25 of one /48.
- Sign-ins answer 503 for the lock that attempts are recorded under.

## Rejected alternatives

- **A tight bound of the username alone.** Anybody who knows a username
  could keep its person out from one place.
- **No bound of the username alone.** Many addresses could then try one
  account as fast as the deployment's bound lets them.
- **A wait that grows with each failure.** A held request holds a
  connection, and the bounds already set the pace.
- **Counting by the full IPv6 address.** One customer has 2^64 of them.
- **A bound of the client for a password change.** The sign-in is known
  and is the narrower holder.
- **A password change in the deployment's bound.** Whoever has an account
  could then fill it for everybody.
- **One list of proxies, passed however many follow.** An address of the
  edge's is then no sign of who wrote the entry before it.
