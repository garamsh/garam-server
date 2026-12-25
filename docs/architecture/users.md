# Users

Human identity. Implemented by `platform/internal/user`, whose
PostgreSQL store is `platform/internal/user/postgres`.

**The `Policies` field is built in part.** A user's directly assigned
policies are stored and carried on the aggregate, and nothing collects
them into a decision: a policy reaches a subject as the policy service
holds it, not through this list.

`User`'s fields are exported and it has no accessors: every one of them
is a value the store writes and reads back, and the aggregate holds no
invariant over any of them
([ADR-0069](./adr/0069-the-aggregates-are-data-carriers-so-the-driver-leaves-the-domain-package.md),
superseding ADR-0051's accessor for this aggregate). `user.New`
remains, because it stamps `CreatedAt` and `UpdatedAt` from one instant
rather than copying what it was passed.

| Field | Meaning |
|-------|---------|
| `GRN` | user identifier (`service_type = "user"`): `usr-` and 32 hex digits drawn at random (`user.NewGRN`), so it says nothing of the person or of how they sign in. An account made before garam ADR-0421 keeps the one it had |
| `Nickname` | display name, not enforced unique |
| `Roles` | directly assigned roles |
| `Policies` | directly assigned policies |
| `CreatedAt`, `UpdatedAt` | insert and last-update instants |

A user's verified sign-in address is not a field of `User`: the mail
domain keeps its hash alone, in `sign_in_addresses`, written where an
account is made with an address, and at each sign-in with a provider
from the address it verified, removed where it verified none, and read
only when a mailed invitation is accepted
([ADR-0359](./adr/0359-garam-mails-an-invitation-through-one-smtp-port-keeps-only-hashes-of-addresses-and-admits-it-only-to-the-account-whose-verified-sign-in-address-it-is.md)).
A user deleted takes the row with it.

How a user signs in is not a field either: `user_sign_ins` leads from a
way to sign in to the user, and goes with them
([sign-in.md](./sign-in.md) §Which account a sign-in leads to).

A user can belong to multiple orgs; membership is recorded only in the
organizations domain (`Membership` / `org_members`), never duplicated on
the user. Roles on the user are direct grants, collected by the api
server alongside group- and project-derived grants at check time
([authz.md](./authz.md)).

A signed-in user changes their own nickname with `PATCH /v1/me`. The
route names no user: the session does, so a person cannot change
another's. The nickname is trimmed and must keep one to 100
characters of UTF-8 text (`user.ParseNickname`) that holds nothing
nobody sees: a control, zero-width or direction character is refused
here and in the name of a bot, a team and a project
(`platform/internal/naming`, ADR-0394 decision 6). The
write is a row no outbox trigger watches, so it raises no feed mark.

A person's own settings are kept on the user row, in `preferences`, so
they follow the person to any computer. `GET /v1/me/preferences` reads them
and `PATCH /v1/me/preferences` changes the fields it names; both name no
user, the session does. A key the stored document lacks reads as its
default, which for the notifications is on: chats, hand-offs and bot
faults each raise a desktop notification until the person turns that
kind off. A fourth, `email`, says the person wants what notifies them
sent to their address as well; it is off until they turn it on
([ADR-0280](./adr/0280-an-agent-reports-its-own-presence-under-its-execution-fence-and-a-member-sets-their-notifications-from-the-web.md)), and
nothing sends the mail yet, so no app offers it (#2862). Like the nickname, the write is one no outbox trigger watches.

`preferences.language` is the language of the apps' words: `en`, `ko`
or `system`, the default, which follows the computer's own. The route
refuses any other value (`user.ParseLanguage`); a `PATCH` that leaves
it out leaves it.
