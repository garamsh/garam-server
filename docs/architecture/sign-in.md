# Sign-in

How a person proves who they are, and the session that carries the
proof afterwards. Implemented by `platform/internal/authn`, which
persists through `platform/internal/authn/postgres` (ADR-0069).

| Type | Responsibility |
|------|----------------|
| `Provider` | OIDC authorization-code flow with PKCE; `google.go` and `apple.go` implement it (ADR-0044 removed the development-only implementation, ADR-0235 added Apple's) |
| `FormPostProvider` | a `Provider` that answers by form post and may post a name its ID token lacks; Apple's (ADR-0235) |
| `Identity` | subject + nickname asserted by a provider |
| `Session` | a user's session, expiring: a browser's, a CLI's of kind `cli` (ADR-0120), or the chat's of kind `chat` (ADR-0460) |
| `SessionStore` | persists sessions keyed by token hash; spends a CLI session's refresh token, and lists and revokes a user's sessions by id |
| `DeviceGrant` | the device code and user code one device sign-in is answered with (RFC 8628) |
| `DeviceStore` | persists device authorizations by their codes' hashes until an approved one is redeemed once for a CLI session; issuing refuses past `MaxLiveDeviceAuthorizations` (ADR-0120) |
| `SignIn` | one way to sign in: its kind (`google`, `apple`, `username`, `email`) and the hash of the subject, the username or the address (garam ADR-0421) |
| `SignInStore` | answers the account a `SignIn` leads to, and writes a new `Account` whole |
| `HeldSignInStore` | keeps a proven sign-in that waits for its person to decide, for ten minutes, and spends it with what it is used for (garam ADR-0462) |
| `SignInGrantStore` | keeps what a provider takes to revoke garam's access, sealed, with the sign-in it came with |
| `OAuthStateStore` | persists the state a login issued, with where it lands and whether the person confirmed their age, until the callback spends it or its lifetime runs out (ADR-0028); issuing refuses past `MaxLiveOAuthStates` live states (ADR-0030) |
| `Password` | a password as typed; renders as a redaction marker in every form, so it cannot reach a log line, a response, or a message (ADR-0041) |
| `Verifier` | the stored Argon2id form of a password, carrying the parameters it was computed under |
| `PasswordCredentialStore` | persists one verifier per user that has a password |
| `PasswordAttemptStore` | bounds the verifications live at once, for a username, a client and the deployment, for a sign-in and an account that change one, and for a known browser (ADR-0041, ADR-0415) |
| `EmailCode`, `EmailFlow` | the digits a mail carries, and what the browser that asked for them holds; neither is good alone, and both render as a redaction marker (garam ADR-0421) |
| `EmailCodeStore` | bounds, keeps and spends the codes, as hashes; makes the account or replaces the password in the transaction that spends one |
| `KnownBrowserStore` | the browsers a person signed in on with a password, by the hash of a random token |

A further provider is a new file implementing `Provider`; call sites
depend only on the interface. Raw session tokens live in cookies, or
with the CLI that holds them; only SHA-256 hashes reach the database,
the state a login issues, a CLI's refresh token and both device grant
codes included.

A password is not a `Provider` and never becomes one: that interface is
an authorization-code flow, and satisfying it would mean inventing a
code. Password sign-in is its own endpoint, and it asserts no
`Identity` — an `Identity` is what a provider asserts, and this path
resolves the user directly. After it the path is the callback's: a
session row and a cookie, unchanged (ADR-0005, ADR-0041). What is
stored is an Argon2id
verifier carrying its own parameters, so raising them invalidates no
row: a sign-in against any other setting re-hashes on its way out.

## Which account a sign-in leads to

`user_sign_ins` holds a row for each way to sign in: its kind and the
SHA-256 of the provider's subject, the username or the address, which
lead to one user (garam ADR-0421). No two rows have one kind and value,
so of two first sign-ins at once one makes the account and the other
signs in to it. The user, the row, the password where there is one and
the verified address are written in one transaction
(`SignInStore.CreateAccount`), and all go with the user. The same person
signing in afterwards gets another account, with another identifier.
An address in common joins nothing: an email account and a Google
account of one address are two accounts until their person adds one's
way to the other's account (§Adding and taking off a way).

- **An account from before keeps its identifier**, which was the
  provider's subject, or `local-` and the username. Migration 000218 gave
  each its row. `SignInStore.Find` gives one that has none its own row at
  its next sign-in.
- **No provider may assert a subject under `local-`**, nor one under
  another's prefix (`reservedSubject`): it would be the former identifier
  of an account that is not the provider's.
- **A name comes from the provider or is "사용자" or "User"**, by the
  browser's language. Neither the subject nor an address stands in for
  one.

**An account is made for a person who confirmed they are 14 or older.**
`registerPassword` refuses with `age_unconfirmed` before it claims an
invitation or counts a sign-up. A provider's login takes `ageConfirmed`
in its form and holds it with the state; a callback that would make an
account without it spends the state, holds what was proven and redirects
to `/register/finish`, which confirms it (§A sign-in that waits). A
login started by `GET` confirms nothing. `verifyEmailCode`
refuses a new account without it before it looks at the code. An account
that is there is never asked, `garam bootstrap-owner` asks nothing, and
the answer is not kept.

**Each way keeps the hash of the address it verified**
(`user_sign_ins.address_hash`), written anew at each sign-in by it. It
finds the accounts of one address and admits an invitation mailed to it
([organizations.md](./organizations.md)), and signs nobody in. Apple's
own address is marked and admits none.

**A provider's login is taken from a request that opens it.** One whose
`Sec-Fetch-Dest` is there and is not `document`, as another page's image
or frame of the address is, is refused with 403 before the bound counts
it. A request without the header is taken.

**Signing in and registering with a password, and both routes of the
mailed codes, take JSON alone**, 415 otherwise, and refuse a request
another site's page made with 403
(`decodeCredentials`), so no page signs somebody in to an account that is
not theirs. A call with no browser's headers, as the site's own server
makes, is let through.

## Signing up with an address

Where `GARAM_EMAIL_SIGN_UP` is true, a person signs up with an address
and replaces a forgotten password by a code mailed to it (garam
ADR-0421). Elsewhere both routes answer 409 `mail_unconfigured`.
`listProviders` names `email` where it is on.

- **An address is one value**, `mail.Address`: ASCII, in small letters,
  with no space round it. `mail.ParseAddress` alone makes one and
  refuses any other byte, and only an `Address` is hashed or mailed to.
  It renders as a mark. An invitation's address and the one a provider
  verified are read by the same function.
- **`requestEmailCode`** counts, looks at `mail_suppressions` and mails
  eight digits, good for ten minutes. It never looks for an account, so
  its answer, its mail and its time say nothing of one. A code that was
  not mailed is ended and stays counted.
- **`verifyEmailCode`** first refuses what the request says by itself,
  then spends one of the flow's five tries, before it compares. With
  `nickname` it makes the account; without, it replaces the password. A
  right code for the wrong one of the two answers `account_exists` or
  `account_absent`, and one for an address that only accounts of another
  kind have answers `account_elsewhere` with the kinds. An address added
  less than `authn.WayTrusted` ago, seven days, to an account that had a
  username before it answers `way_added_recently` for a password to
  replace, since the username signs in with it too
  (`authn.CheckReset`, garam ADR-0462 decision 6). Each gives the try
  back and changes nothing.
- **One transaction** spends every code of the address, writes the
  account or the password, ends every other sign-in, approved device and
  preview session of the account, forgets the browsers known for it,
  makes the new session, and records `password_reset`
  ([audit.md](./audit.md)). The password's row is locked first, as it is
  for a change.
- **A sign-in by password makes its session only under the password it
  checked** (`SessionStore.CreateByPassword`): it holds the row while it
  writes, so a replacement at the same time ends the session or keeps it
  from being made.
- **The site keeps the flow in its form alone**
  (`site-web/src/features/auth/components/email-code-form.tsx`): not in
  a URL, a cookie or a store, so a reload begins again. After
  `account_exists` or `account_absent` it asks before it sends the code
  a second time.
- **The address is told of a replaced password** after the change,
  within five seconds or not at all. The words of both mails are in
  `platform/internal/api/email_mail.go`.
- **What is stored opens nothing.** `email_codes` holds hashes of the
  flow, of the address, and of the code with the flow. A row bounds
  the codes asked for in its day and is deleted within ten minutes of
  its end, by `serve api` or by the next code.

The bounds are constants in `platform/internal/authn/email_code.go`:

| Counted by | In an hour | In a day |
| --- | --- | --- |
| Address, without what stands after a `+` | 5 | 10 |
| Client, an IPv4 address or an IPv6 /64 | 10 | 30 |
| IPv6 /48 | 50 | 150 |
| Deployment | 300, the last 60 for known browsers | 2,000, the last 200 for known browsers |
| Known browser's address, in place of the first three | 5 | 10 |

**A browser that signed in with a password is known** for 180 days from
its last sign-in, by a random token in the cookie `garam_known`, whose
hash is kept with the way to sign in and goes with it. Its wrong
passwords hold ten slots of the browser's and 100 of the account's, and
none a stranger can fill; its codes are counted as the table says. The
token opens nothing and skips no check, and signing out leaves it.

An account made with an address signs in by `loginPassword`, whose
`username` is an address where it holds an `@`. While codes are mailed,
`registerPassword` is refused 409 `email_required`, with an invitation
as without one; accounts with a username sign in as before.

## A sign-in that waits

A provider's sign-in that no account can be made of at once is held:
nobody confirmed the age, or an account has the address and the provider
vouches for it (garam ADR-0462 decision 9). The callback spends the
state, writes a row of `held_sign_ins`, gives the browser the cookie
that names it and redirects to `/register/finish`
(`platform/internal/api/held_sign_in.go`).

- `GET /v1/auth/held` says what is held and, where the provider vouches
  for the address, how the accounts that have it are signed in to.
  Google vouches for a `@gmail.com` address and one of a hosted domain,
  and Apple for every address it verifies.
- `POST /v1/auth/held/account` makes the account, or signs in to the one
  the way got meanwhile. It asks for the age, and for `separate` where
  accounts have the address.
- The row is deleted in the transaction that uses it, so it is good once
  and a refusal leaves it. Signing out deletes it. A row past its ten
  minutes is deleted as a lapsed code is.
- The cookie is `__Host-garam_held_sign_in` where cookies are secure,
  and has no prefix on a stack over http.

## Adding and taking off a way

`/v1/me/sign-ins` lists the ways of an account, adds one and takes one
off (garam ADR-0462,
[ADR-0453](./adr/0453-an-accounts-ways-to-sign-in-change-under-a-lock-of-its-row-and-a-session-is-made-only-while-the-way-it-came-by-is-there.md);
`platform/internal/api/sign_in_change.go`). An account has one way of a
kind at most.

- **Who may.** A browser's session, or garam's own app's, whose person
  signed in at most `user.FreshSignIn` ago. Any other is refused, and so
  is an account being deleted.
- **Adding takes one proof**: what is held for the browser, a mailed
  code with a password where the account has none, or, from the app
  alone, an ID token bound to its key. A login that is to add a way is
  started by the site's own page with `add`, is tied to the sign-in it
  was started on, and comes back held. One held by an ordinary login is
  added only to an account that has the address it vouches for.
- **Taking off is one rule**, `authn.CheckRemoval`: not the last way,
  not the one this person signed in by, and none older than theirs until
  theirs is there for `authn.WayTrusted`, seven days. The last of email
  and username takes the password with it.
- **Both hold the account's row** while they decide and write, so of two
  at once the second sees what the first left. They hold the sign-in
  they are made on as well, and are refused where it ended meanwhile.
- **A session names the way it came by** (`sessions.signed_in_by`), and
  an approved device too. Each is written only while the account has the
  way. Taking it off ends them, with those that name none and every
  preview session. Adding ends nothing.
- **Every sign-in is told**, the one that made the change too: `GET
  /v1/me` carries `signInChanges`, the changes of thirty days
  ([audit.md](./audit.md) §A person's own account).
- **The address at hand is mailed too.** The browser keeps the address
  its person signed in with for ten minutes in `garam_sign_in_address`,
  bound to the session's token, so it is read on that sign-in alone.

## What Apple tells garam

Apple sends a signed notice to `POST /v1/auth/apple/notifications` when a
person takes their consent back, deletes their Apple Account, or turns
the forwarding of its address off or on (garam ADR-0462 decisions 21 to
23; `platform/internal/api/apple_notification.go`). The route is there
only where garam signs in with Apple.

- **`authn.AppleNotices` takes a notice** with Apple's signature and
  issuer, with one audience that is garam's on the web or in the app,
  and with a time of issue and a time of the event that are at most a
  minute ahead. Any other is refused 401, is logged and changes nothing.
  A body is bounded at 9 KiB. A notice does not expire: an old one ends
  only what is older than it.
- **Consent taken back, or the Apple Account deleted**, ends the
  sign-ins that came by Apple up to the notice's time, those that name
  no way, and what was opened from them (`SignInStore.EndSignIns`). A
  later sign-in stays, and so do the account and its ways. The same
  notice again ends nothing more.
- **Any other notice** is logged and answered 200.
- The answer does not say whether garam knows the person.

## An account being deleted

One place refuses an account whose deletion was asked for (garam
ADR-0420, [users.md](./users.md) §Deleting an account): the
`SessionStore`. `Get` and `GetByID` answer `user.ErrAccountClosing`, and
`Refresh` and `RefreshDevice` find no live token, so every route, every
exchange and every bot's delegated token that stands on a session is
refused with it. `GetClosing` answers such a session, and only the
routes of `/v1/me/deletion` call it. A registered bot's own credential
is refused while its registrant's account is being deleted.

Signing in is not refused, so that the person can take it back, until
erasing begins: then each way to sign in answers `account_erasing`, and
only to who gave the right password, the right code or the provider's
word. An authorization request on such a session is sent to `/login`,
as one with no session is, and there the site reads the deletion and
offers to take it back. The phone app does so with the session it signed
in itself, which is not refreshed meanwhile
([ADR-0461](./adr/0461-the-phone-apps-session-asks-for-the-deletion-of-its-account.md)).

## Passwords

A signed-in person replaces their password from a browser session by
giving the current one, and every other sign-in of the account ends
([ADR-0378](./adr/0378-a-person-changes-their-own-password-from-a-browser-session-and-every-other-sign-in-ends.md)).

Anyone may register a password account, and joining an organization
stays by invitation
([ADR-0353](./adr/0353-anyone-registers-a-password-account-and-joining-an-organization-stays-by-invitation.md)).
A registration that presents an invitation creates the membership it
names and answers it beside the user; one that presents none creates the
account alone. Nothing gates the second, so it records a row in
`sign_up_attempts`, with the client's address, before it hashes or
writes anything, and keeps it for ten minutes. It is refused past
`MaxLiveSignUps` for the deployment, `MaxSignUpsPerNetwork` for an IPv6
/48 or `MaxSignUpsPerClient` for the client, and past any a registration
answers 429 and creates nothing. The table is the sign-ups' own, so
filling it sheds no password sign-in. The client's address is the peer,
or, from a peer `GARAM_API_TRUSTED_PROXIES` lists, the rightmost
`X-Forwarded-For` address no listed proxy holds; the site's register,
sign-in and code actions carry the chain on, and `garam_known` both ways
(`site-web/src/features/auth/api/sign-in-request.ts`). An address of
`GARAM_API_EDGE_PROXIES`, a service in front of those that others send
through too, is passed once, and the entry before it is the client. One
client is an IPv4 address or an IPv6 /64, and a /48 has looser bounds of
its own. `registerOpen` in `platform/internal/api/password.go` and
`Proxies` in `platform/internal/api/client_address.go` carry it.

A password is tried a few times and no client keeps another out
([ADR-0415](./adr/0415-a-password-is-tried-a-few-times-for-one-username-from-one-client-and-no-client-keeps-another-out.md)).
A sign-in that fails holds its slot for ten minutes in six bounds: ten
of one username from one client, 50 of one username from one IPv6 /48,
500 of one username from everywhere, 100 of one client, 500 of one IPv6
/48, and the deployment's, the last resort. Past any of them a sign-in
answers 429, hashes nothing and takes no slot, so one client fills no
username's bound. An account that is not there is counted as one that
is. A password change is counted apart: ten for the sign-in its session
belongs to and 100 for the account. So is a sign-in from a known browser
(§Signing up with an address). The bounds are read and the row
written under one lock, so requests that arrive at once pass none
together; one that waited two seconds for it answers 503.

Every cookie the api sets is host-only (ADR-0131). A person signs in
on the site, and another of garam's apps signs in as a client of the
issuer, by the authorization code below (garam ADR-0340): the console
as the `web` client `console`, from its server
(`platform-web/src/lib/oidc.ts`), and the desktop app as the `native`
client `desktop`. A return path is a console path, or the issuer's
authorization request (`/api/oauth/authorize?…`) the site's `/login`
was sent with as `continue`, under the rule
`lib/platform-sdk-ts/src/return-path.ts` and
`platform/internal/api/return_path.go` both hold and
`api/return-path-vectors.json` tests. A sign-in on the site lands on
`continue`: a provider sign-in holds it with its state, and a password
sign-in redirects to it. The console path that request carries as
`next` is read only to name an invitation and carry it to `/register`
(`site-web/src/lib/sign-in-target.ts`). Registering lands in the
organization the invitation joined, or on the console's front page
where it presented none, unless `continue` is another client's than
the console's, which it lands on instead.

A `web` client's session records the sign-in it came from
(`sessions.signed_in_from`) and expires with it, and signing out or
revoking any session of that family deletes the sign-in, which takes
every client session opened from it with it.

A browser that signs in while it holds a session cookie ends that
cookie's sign-in the same way, whoever's it is: the cookie is written
over, and nothing could sign it out afterwards. The sign-ins of other
browsers, devices and apps stand. Where the end fails, no cookie is
written.

A wrong password and a username or address no credential belongs to are
one refusal, in message and in the work done: the second verifies
against a verifier derived from random bytes rather than returning
early.

A callback completes once because the state it carries is spent from a
row, not because the response asked the browser to drop the cookie
holding it (ADR-0028). The state's own lifetime bounds the row, so a
record cannot outlive what it is checked against or lapse before it.
Issuing refuses once `MaxLiveOAuthStates` states are live, which bounds
the write rate the unauthenticated login endpoint can be driven at to
that many rows per flow lifetime, for every replica at once — the bound
is decided in the statement that writes, not held by any one process
(ADR-0030).

Tests outside this repository get their first signed-in user from
`platform/tests/testprincipal`, which creates a fresh local database and
writes the user and its session through the stores above (ADR-0081). No
release image and no `garam` binary carries it, so it is no path into a
deployment. The test image carries it beside `garam` and the
migrations, as files a consumer copies out and runs against its own
local Postgres (ADR-0092).
`platform/tests/testprincipal/README.md` is its contract and invocation,
the test image's included.

## Signing a client in by the authorization code

garam's issuer signs its registered clients in by OpenID Connect's
authorization code with PKCE (garam ADR 0340).
`platform/internal/identity/code_flow.go` holds the flow;
`GARAM_IDENTITY_CLIENTS` the clients
([deployment-contract.md](./deployment-contract.md) §The identity
issuer is off until it is named). The issuer is an https URL, except
that `http` is taken for a `localhost` or `.localhost` host, the one
rule `ParseIssuer` and a web client's redirect URI share
(`platform/internal/identity/clients.go`), so the local stack's
issuer, `http://garam.localhost:3001/api`, is the site's origin; the
chart renders https alone.

- **Authorization.** `GET /oauth/authorize` under the issuer, which is
  the site's origin with `/api`, so it reads the site's `garam_session`
  cookie and never a bearer. With no session it redirects to the
  site's `/login?continue=` and the request, with `again=1` where
  `prompt=login` asks for a sign-in although there is a session; with
  one, to the client's
  redirect URI with `code`, `state` and `iss`. `S256` is required; an
  unknown client or a redirect URI the client did not register is
  answered 400 and never redirected.
- **The code.** `oauth_authorization_codes` holds its hash with the
  client, the redirect URI, the challenge, the nonce and the sign-in,
  for `AuthorizationCodeTTL`, a minute. The token request deletes the
  row before comparing anything, so a code buys one answer and a
  wrong verifier spends it.
- **What it opens.** A `web` client's session is one more session of
  the sign-in (`sessions.signed_in_from`), ending with it, with no
  refresh token. A `native` client's is a
  session of kind `cli`, named for the client and bound to the key of
  the proof its redemption carried, with an access token of an hour
  and a refresh token of 90 days, refreshed at `POST /oauth/token`
  under `refresh_token` (ADR-0370).
- **What it answers.** `access_token` is the session's token. The ID
  token is RS256 under the issuer's key: `aud` the client, `sid` the
  session opened, `auth_time` the sign-in's time and the request's
  `nonce`. `GET` or `POST /oauth/userinfo` answers `sub` and `name`
  for any live session's token presented as a bearer.

- **A native client's session is bound to a key.**
  [ADR-0370](./adr/0370-a-native-clients-session-is-bound-to-the-key-its-code-redemption-proved-refreshes-only-by-that-key-and-lapses-after-ninety-days-unused.md)
  has the code redemption and each refresh of a native client carry a
  DPoP proof with a nonce garam issued (`invalid_dpop_proof`,
  `use_dpop_nonce` and `DPoP-Nonce` at `POST /oauth/token`). The session
  row keeps the proof's key as `cnf_jkt`, the client's `device_name` and
  `last_used_at`. A refresh names the key, so another key's refresh is
  `invalid_grant` and spends nothing, and the CLI's refresh at the
  device grant's endpoint reads no bound row. A device's refresh token
  lapses 90 days after its last redemption or refresh, where the CLI's
  keeps `CLIRefreshTTL`; `GET /v1/me/sessions` lists a device by its
  name with `lastUsedAt`. That session is the device a bot's token is
  obtained from, and revoking it cuts the device (ADR-0362 decision 8).
  A native client's session opened before it has no key and is
  refused at its next refresh.
- **A lost answer to a refresh does not sign the device out.**
  [ADR-0458](./adr/0458-a-devices-spent-refresh-token-is-taken-once-more-within-a-minute.md)
  has the token the last refresh spent taken once more within a minute,
  by the same key and only while the next one is unspent; the pair of
  the lost answer dies.

A client of kind `chat` is a web client whose session is of kind
`chat`. `SessionStore.Get` and `GetByID` do not return such a session, so
every reader refuses it, the issuer's token exchange and authorization
endpoint among them; `GetWithChat` does, and the routes of a person's
devices, `GET /v1/me` and the sign-out alone read through it. Signing out
of it ends the sign-in.

A sign-out elsewhere reaches the chat's origin with a value given for
one use
([ADR-0460](./adr/0460-the-chat-with-a-pcs-bots-is-served-by-a-server-of-its-own-and-its-session-is-a-kind-that-only-the-remote-routes-read.md)).
Before it signs out, a browser session asks for one. Where its sign-in
has a `chat` session, the API keeps the hash of the value beside that of
the session's token for a minute and answers the origin's `/auth/sign-out`
with the value; where it has none, it answers no address. The value is
spent once, for the token of the session it was made for, and a spend
signs nobody in. A `chat` session has five values live at most.

The console and the site ask for the value as they sign out, and send the
browser to the address once the sign-out has succeeded. Any failure to get
a value, within three seconds, leaves the sign-out going where it goes
without a chat. A sign-out form posted before the page's script runs asks
for none: the pages' `form-action` does not let its redirect leave for the
chat's origin. A browser's session of an account being deleted is given a
value too, since the site's closing screen is where such an account signs
out.

`garam chat` signs a browser in as its client, with a state, a nonce and
a PKCE verifier held in a cookie of its origin, and keeps the session's
token in the cookie `__Host-garam_chat`
(`platform/internal/chatweb`). While the API takes that token,
`/auth/sign-in` starts nothing and sends the browser to `/`, so that no
navigation from another site adds a session.
`GET /auth/sign-out?value=…` spends the value for that cookie's token,
and only where the API takes it answers `Clear-Site-Data: "storage"` and
expires the cookie. Either way it then sends the browser to the
configured sign-in address. A `POST /v1/auth/logout` of the chat's own
page that the API answers `204` or `401` leaves the browser the same
way.

## Signing in from the app's own screens

[ADR-0452](./adr/0452-the-phone-app-signs-a-person-in-from-its-own-screens.md)
has `POST /v1/auth/app/session` sign a person in from the phone app's own
screens: a client registered `inApp` sends one credential with a DPoP
proof, and gets the tokens of a device session bound to the proof's key.
`platform/internal/api/app_session.go` serves it and calls what the web's
sign-in calls; `platform/internal/authn/app_token.go` checks a provider's
ID token and states the nonce it carries. `GOOGLE_APP_CLIENT_IDS` and
`APPLE_APP_CLIENT_ID` name the app's client ids
([deployment-needs.md](./deployment-needs.md)).

## Sign in with Apple

Apple is a provider with three differences, each decided in ADR-0235.

- **The client secret** is an ES256 JWT `apple.go` signs per exchange
  with the team's Sign in with Apple key, naming the team, the key and
  the Services ID, alive five minutes. The key is the `.p8` file at
  `APPLE_PRIVATE_KEY_FILE`, read under the key file rule (ADR-0015) and
  parsed at start; the chart copies it from a Secret
  (`deploy/charts/garam/README.md` §Values a deployment must supply,
  `api.apple`). Apple is registered when all five of
  `APPLE_CLIENT_ID`, `APPLE_TEAM_ID`, `APPLE_KEY_ID`,
  `APPLE_PRIVATE_KEY_FILE` and `APPLE_REDIRECT_URL` are set, and part
  of them refuses the start.
- **The answer is a form post.** Apple posts the code and state
  cross-site, which carries no `SameSite=Lax` cookie, so
  `POST /v1/auth/callback/{provider}` decides nothing and answers 303 to
  the same URL with them in the query: the top-level `GET` carries the
  login's cookies, and the callback above runs unchanged. A post whose
  state is not the shape every issued state has is refused before the
  state reaches a cookie. A post carrying an error is a sign-in that
  stopped at Apple, and goes back to `/login` with `error` naming a
  cancel or a failure, which the page says in words. The ID token
  is checked for an RS256 signature, issuer, audience and expiry as
  Google's, for an issued-at that is present and not ahead of this
  server's clock by more than a minute, and for the nonce
  `AuthCodeURL` sent, derived from the PKCE verifier.
  The name Apple posts on the first authorization alone rides a cookie
  bound to the state to the `GET`, and names the account it creates;
  without one it is called as any account without a name is.
- **An email address is no nickname.** With Google and with Apple, an
  email address given as a name is taken as none (ADR-0394 decision 6).
- **The subject** is `apple-` and 128 bits of the SHA-256 of Apple's
  subject. No other provider may assert a subject under `apple-`, and
  Apple may assert none outside it.

## The CLI's session

The CLI signs a person in by the device grant (RFC 8628) and holds a
session presented as a bearer (ADR-0120). `garam login` asks
`POST /v1/auth/device` for a device code and a user code, and the person
approves the user code on the console's `/device` page, signed in there
as they always are (`POST /v1/auth/device/approval`). The CLI polls
`POST /v1/auth/device/token` meanwhile, answered RFC 8628's errors until
the approved code is redeemed. The redemption opens the session and
deletes the authorization in one transaction, so a code opens one
session.

- **Lifetimes.** A code lives `DeviceCodeTTL`, ten minutes, and is
  polled every `DevicePollInterval`, five seconds. A poll earlier than
  that answers `slow_down` and moves the code's interval
  `DeviceSlowDownStep` later. A lapsed row is kept an hour, so a late
  poll reads `expired_token` rather than an unknown code.
- **The session.** It is a row of `sessions` of kind `cli`, naming the
  approving user and carrying the name the CLI sent (`client_name`). Its
  access token lives `CLIAccessTTL`, an hour, and its refresh token
  `CLIRefreshTTL`, thirty days. A refresh at the same token endpoint
  replaces both in one statement, so a refresh token is spent once. The
  prune that every browser sign-in runs spares a CLI row whose refresh
  token is live.
- **Presentation.** `Authorization: Bearer` is accepted wherever the
  `garam_session` cookie is, and a request carrying an `Authorization`
  header is read by it alone. A malformed header or a dead token is
  refused even beside a live cookie. `POST /v1/auth/logout` revokes the
  session either presents, and expires the cookie only when the cookie
  presented it.
- **Listing and revoking.** `GET /v1/me/sessions` lists a person's live
  sessions of both kinds by an id that is not the token's hash, marking
  the one the request came on. `DELETE /v1/me/sessions/{session}` revokes
  one, and answers 404 for an id the person holds no session by.
- **Bounds.** Issuing refuses once `MaxLiveDeviceAuthorizations`, 1024,
  are live, decided in the statement that writes, as ADR-0030 bounds a
  login state.

- **Exchange, built.**
  [ADR-0141](./adr/0141-garam-is-an-oidc-issuer-that-exchanges-sessions-for-audience-bound-tokens-and-services-call-the-policy-service-directly.md)
  lets the CLI exchange this session's access token for a JWT of at
  most 300 seconds bound to one service
  ([machine-identity.md](./machine-identity.md) §The issuer). The
  session itself is unchanged, and revoking it refuses the next
  exchange.

The `/device` page is the console's
([web-app.md](./web-app.md) §What it serves). No read answers a pending
code's client name, so the page shows the code the person entered, to
compare with their terminal, and whom approving signs the CLI in as
(ADR-0120 §Consequences).
