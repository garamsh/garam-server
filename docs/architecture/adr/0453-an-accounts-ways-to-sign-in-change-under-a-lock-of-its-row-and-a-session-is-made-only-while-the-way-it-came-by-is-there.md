# ADR 0453: An account's ways to sign in change under a lock of its row, and a session is made only while the way it came by is there

> Status: accepted, built; supersedes in part
> [ADR-0359](./0359-garam-mails-an-invitation-through-one-smtp-port-keeps-only-hashes-of-addresses-and-admits-it-only-to-the-account-whose-verified-sign-in-address-it-is.md)
> (where the hash of a verified address is kept)
> Date: 2026-12-27

## Context

garam ADR-0462 has a person add and take off ways to sign in, by proving
both sides, and has a proven sign-in with no account wait for its
person. Its rules hold only if they hold for requests that arrive at
once:

- Two sign-ins that each take the other's way off, at once, would leave
  an account nobody gets in to.
- A sign-in under way while its way is taken off would open a session
  after the ones by that way were ended.
- Adding an address reads whether the account has a password, which
  taking off a username erases.

One release also runs beside the one before it while a deployment rolls
out, and the older one writes the rows it knows.

## Decision

1. **The account's row in `users` is the lock.** Adding and taking off
   begin with `SELECT … FOR NO KEY UPDATE` of it, and read the ways and
   the password after. What the rules ask, whether a way is the last
   included, is decided there (`authn.CheckRemoval`) and nowhere before.
   Asking for a deletion locks the same row, so an account that is being
   deleted is refused under it. The lock is not `FOR UPDATE`: that one
   would hold up every write that names the account in a foreign key.
   - The row of the sign-in the change is made on is held next, `FOR KEY
     SHARE`, and a change whose sign-in ended meanwhile is refused.
   - What proves an addition is spent after both. Signing out takes the
     sign-in's row and then what was held for it, so the two never wait
     for each other.
   - A mailed code replaces a password under the lock of the password,
     and reads there whether the address may (`authn.CheckReset`).
2. **A session holds its way as it is written.** `sessions.signed_in_by`
   names the kind. The statement that writes the row reads the way `FOR
   KEY SHARE` and writes nothing where it is gone, and so does the one
   that approves a device. Taking a way off deletes its row, which waits
   for them, and ends what came by it in later statements, which see
   what they wrote. The approvals are ended before the sessions, so a
   device that redeems one meanwhile is waited for and its session
   ended.
3. **An unknown way counts as any.** A session, or an approval, of
   before keeps none. It is ended with every way that is taken off, and
   takes none off itself. A session a web client opened reads the way of
   the sign-in it was opened from.
4. **`user_sign_ins` keeps the hash of the address** its way verified,
   and whether it is one of Apple's own. A unique index has an account
   hold one way of a kind. `sign_in_addresses` is read by nothing and
   stays for the release before this one. A later release drops it. An
   email way is known by its own hash too, since the older release
   writes it without the address.
5. **An account whose identifier a way made is led to by that way only
   while it has none.** `SignInStore.Find` gives such an account its way
   at the first sign-in by it. A way that was taken off stays off, and
   its person may make another account with it.
6. **A held sign-in is a row of `held_sign_ins`** under the hash of the
   cookie's value, and whatever uses it deletes it in the same
   transaction: of two at once one does, and a refusal leaves it. One to
   be added names the sign-in it was started on by a foreign key and
   goes with it.
7. **The address at hand is in the browser alone.** The cookie carries
   it with an HMAC keyed by the session's token, which the browser holds
   and garam keeps only the hash of. It is good with that sign-in and as
   it was written, and needs no key of the deployment's.
8. **What revokes garam's access at Apple is kept with the sign-in** in
   `sign_in_grants`, sealed under the key that seals the connections'
   tokens and bound to the session's row. A deployment without that key
   keeps none, and the person is told to end the access themselves.
9. **A change is told from the account's audit events.** The row names
   the kind, and every sign-in is told of it for thirty days, by the
   time of the change and not by the row's number, which would count
   what garam records.
10. **Apple's notice ends what a way opened up to its time** by the
    statements that end it as the way is taken off, given that time. A
    device counts by when its person signed in, and a held sign-in by
    when it was held. It is deleted after the sessions, in the order of
    signing out. The way stays, so nothing is decided and the account's
    row is not locked, and no notice is stored.

## Consequences

- A sign-in reads one more row, by its key.
- A person whose every session is from before signs in again to change
  their ways, as the ten minutes ask of them anyway.
- The cookie of a held sign-in is named `__Host-` only where cookies are
  secure. A stack over http drops the prefix, as a browser refuses it
  there.
- A session made by the release before, while the two run side by side,
  has no way and ends with the next one that is taken off.

## Alternatives considered

- **A row of locks for each account.** It needs a row to exist before
  the first change, and a deletion would have to take both.
- **Serializable transactions.** Every write of a session would have to
  be one, and be run again when refused.
- **A key of garam's for the cookie of the address.** One more secret to
  keep and to change, for a value that has to end with the sign-in.
- **Ending every session as a way is taken off.** It signs the person
  out of devices the way never opened, which they would take for a
  fault.

## Signs the decision was wrong

- Taking a way off waits long enough behind sign-ins that people meet
  it.
- A session is found whose account has not the way it names.
