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

1. **A verification that failed holds a slot for ten minutes in four
   bounds.** One that succeeds gives its slot back at once.

   | Bound | Slots |
   | --- | --- |
   | One username from one client, or one session that changes its password | 10 |
   | One username from everywhere | 500 |
   | One client, whatever the usernames | 100 |
   | The deployment | 8192 |

   Past any of them the answer is `429 resource_exhausted`, and nothing
   is hashed. The numbers are in
   `platform/internal/authn/password_attempt_store.go`.
2. **The bound of a username alone is loose.** One client holds ten of
   its 500 slots at most, as an attempt that is refused takes none, so
   nobody keeps a person out of their account from one place.
3. **The deployment's bound is the last resort.** It holds the cost of
   Argon2id where the callers have many addresses, at about 14
   computations a second.
4. **One client is an IPv4 address or the /64 of an IPv6 one,** for
   sign-ups too. A network hands a customer at least a /64, and every
   address in it is theirs to use.
5. **A password change is counted for its session** and for the
   deployment. It is no sign-in, so it takes none of the client's slots
   nor of the username's, and what others type never stops it.
6. **An account that is not there is counted as one that is.** A row
   keeps hashes, of the username and of it with the client, as what is
   typed as a username may be a password.
7. **Attempts that arrive at once do not pass a bound together.** The
   bounds are read and the row is written under one lock of the
   database, across every replica, and so for sign-ups. They are read
   once without the lock before, so that a caller past a bound waits for
   nobody.
8. **The site carries the visitor's chain of addresses on with a
   sign-in,** as ADR-0353 decision 4 has it with a registration.

## Consequences

- **A deployment lists its proxies before it runs this.** With none
  listed, the site's address is every visitor's: 100 failures in ten
  minutes, by anyone, refuse every password sign-in through the site.
- **People behind one address share its 100,** and ten wrong tries at
  one username refuse that username there. Another network, or Google and
  Apple sign-in, stays open.
- **Many addresses still try one account,** 500 times in ten minutes
  between them. A password is at least the length ADR-0041 has it.
- **Fifty clients can hold a username at its bound,** and its person
  then waits up to ten minutes to sign in with a password. A session
  they have goes on, and changes its password.
- **A caller with a thousand addresses can fill the deployment's bound**
  and refuse password sign-ins for up to ten minutes.

## Signs the decision was wrong

- People in one office are refused while none of them guesses.
- A username meets its bound of 500 more than now and then.
- Sign-ins wait for the lock that attempts are recorded under.

## Rejected alternatives

- **A tight bound of the username alone.** Anybody who knows a username
  could keep its person out from one place.
- **No bound of the username alone.** Many addresses could then try one
  account as fast as the deployment's bound lets them.
- **A wait that grows with each failure.** A held request holds a
  connection, and the bounds already set the pace.
- **Counting by the full IPv6 address.** One customer has 2^64 of them.
- **A bound of the client for a password change.** The session is known
  and is the narrower holder.
