# ADR 0359: garam mails an invitation through one SMTP port, keeps only hashes of addresses, and admits it only to the account whose verified sign-in address it is

> Status: accepted; superseded in part by
> [ADR-0453](./0453-an-accounts-ways-to-sign-in-change-under-a-lock-of-its-row-and-a-session-is-made-only-while-the-way-it-came-by-is-there.md)
> (the hash of a verified address is kept with each way to sign in);
> decision 3 amended by
> [ADR-0476](./0476-a-domain-is-proved-by-garams-own-value-and-looked-at-every-hour-raw-email-comes-from-one-port-and-is-sealed-and-a-send-is-judged-by-the-run-it-is-made-in.md)
> (the addresses of a bot's email are kept, sealed); decision 9 amended
> by
> [ADR-0487](./0487-a-member-is-added-on-one-page-which-shows-the-invitation-link-it-made-until-the-page-is-left.md)
> (the form is the add member page's, not a dialog's)
> Date: 2026-12-21

The owner decided that garam sends its email through Amazon SES and that
its first use is the organization invitation. This records how garam
sends, what it keeps of an address, how it hears of a bounce, and what
a mailed invitation admits. The review of garam-server#132 refused the
first draft, which bound an address to the first account that accepted
an invitation mailed to it, and the PM decided what replaces it; that
decision is items 4 and 5. It amends
[ADR-0357](./0357-an-invitation-link-is-not-a-key-so-the-console-shows-it-with-copy-first-and-no-acknowledgement-and-keeps-the-last-one-on-the-page.md)
in where the invitation dialog puts the link; the link itself, and
everything ADR-0357 says of it, stand.

## Context

- **An account has no email column.** A user is a username, a display
  name and the provider it signed in with ([users.md](../users.md)).
  Google and Apple tell garam at each sign-in which address they
  verified the person holds, and garam kept none of it.
- **An invitation is a bearer link.** It admits whoever holds it, once,
  before it expires ([ADR-0006](./0006-invitation-tokens.md)). Mailing
  it narrows who holds it only if nobody else is handed the token and
  acceptance is checked against the address.
- **Binding an address to whoever accepts first lets anyone take it.**
  In the first draft the administrator who asked for the mail was
  answered the token, and anyone the link was forwarded to could open
  it. Either could accept with an account of their own and so hold the
  address in every organization, for good, against its owner.
- **A mail service is chosen by the deployment, not by garam.** SES is
  the owner's choice for garam.sh; another deployment may run its own
  relay. Every such service accepts SMTP with STARTTLS and a credential.
- **A mailbox that bounces or complains must stop receiving.** SES
  reports both through Amazon SNS, which signs each message it posts.

## Decision

1. **Mail goes through one port.** `mail.Sender` is the port
   (`platform/internal/mail/sender.go`); its one adapter speaks SMTP,
   refuses a server that does not offer STARTTLS before any credential
   is sent, and authenticates with PLAIN
   (`platform/internal/mail/smtp`). There is no SES-specific code: the
   service changes with `GARAM_MAIL_SMTP_HOST`, its port, user and
   password. The password is read from `GARAM_MAIL_SMTP_PASSWORD` or a
   file named by `GARAM_MAIL_SMTP_PASSWORD_FILE`, never both. From and
   Reply-To are configured (`garam <noreply@garam.sh>` and
   `support@garam.sh` in the chart's comments), as is the console URL
   the mailed link points at.
2. **Without a host, garam sends no mail.** Every other `GARAM_MAIL_*`
   set without the host is refused at start. An invitation then has no
   address field in the console, and `createInvitation` with an `email`
   answers 409 `mail_unconfigured` and creates nothing; a link is made
   and passed on by hand, as before.
3. **garam keeps a hash of an address, never the address.** The address
   is lowercased and trimmed and its SHA-256 is stored: on the
   invitation (`invitations.email_hash`), as a user's verified sign-in
   address (`sign_in_addresses.address_hash`), and on a suppression
   (`mail_suppressions.address_hash`). The address itself lives only in
   the request that creates the invitation, the mail it sends, and the
   sign-in that reads it from the provider. It is written to no log, at
   any level, here or in the event endpoint.
4. **A mailed invitation's token goes to the mailbox alone.** The answer
   to `createInvitation` with an `email` carries no `token`, and the
   console never shows a link for it. A forwarded link is the one way
   another person comes to hold it, and item 5 decides what that admits.
5. **A mailed invitation admits only the account whose verified sign-in
   address it was mailed to.** At each sign-in garam keeps the hash of
   the address the provider says it verified (Google's `email` where
   `email_verified` is true; Apple's likewise, unless it is a private
   relay address, which is Apple's and not the mailbox an invitation is
   mailed to), and forgets it where the provider verified none. A user
   holding a verified address accepts a mailed invitation only where the
   two hashes match; any other is refused 403 `invitation_other_account`,
   the invitation stays unspent and nothing is added. So a forwarded
   link cannot be accepted by another account that signs in with a
   verified address.
   An account holding no verified address, which is every password
   account and an Apple account behind a private relay, accepts a mailed
   invitation as it would a link. The binding is the invitation's own:
   it is spent once, by one account, in its organization alone, and
   revoking it before then ends it. Nothing outlives the invitation and
   nothing reaches another organization. The comparison is made in the
   transaction that spends the invitation and adds the member, after the
   claim, so of two accounts accepting at once one is admitted.
6. **A mail garam cannot send leaves no invitation.** An address on the
   suppression list is refused 409 `mail_suppressed`, and an
   organization that mailed 50 invitations in the last hour is refused
   429 `mail_rate_limited`, both before anything is written. A mail the
   service refuses or cannot be reached for deletes the invitation it
   carried, since nobody else holds its token, and is answered 503
   `mail_failed`. The console says why and offers a link instead. garam
   does not retry.
7. **The mail is short, in Korean then English, with one button.** The
   subject is `[garam] {org} 초대 · Invitation to {org}`. The body names
   the organization and the role, not the inviter, and its one action is
   the button `초대 받기 · Accept invitation` to
   `<console>/console/invitations/<token>`, with the expiry stated. It
   is sent as `multipart/alternative`, plain text and HTML
   (`platform/internal/api/invitation_mail.go`).
8. **Bounces and complaints arrive at `POST /mail/sns`.** It is served
   by `garam serve api` on its listener, outside the specification, as
   `/metrics` is, and reached through the web app as
   `<console>/api/mail/sns`. A message is taken only if its SNS
   signature verifies (versions 1 and 2) against a certificate fetched
   over https from an `sns.<region>.amazonaws.com` host, following a
   redirect only to another such URL, and only if its topic is in
   `GARAM_MAIL_EVENT_TOPICS`; anything else is 403. A subscription
   confirmation is confirmed by fetching its SubscribeURL, on the same
   host rule. A permanent bounce or a complaint suppresses the
   address's hash; a transient bounce is ignored. A suppression that
   fails to store answers 503 so SNS delivers it again. With no topic
   configured the endpoint is not served.
9. **The link moves under ⋯ where mail is on.** The invitation dialog
   asks for an email address and sends; "Create a link instead" under
   ⋯ makes a link with no address, and the link view of ADR-0357 shows
   it. Where mail is off, the dialog is ADR-0357's.

## Consequences

- An invitation reaches a person without an administrator copying
  anything, and neither the administrator nor a person the link is
  forwarded to can accept it with an account verified for another
  address.
- An account with no verified address can still accept a mailed
  invitation whose link reached it. That is the link's own reach, kept
  to the one invitation; it is the gap a password account leaves, and
  closing it means verifying an address garam does not hold.
- A person whose provider verified an address other than the one they
  were invited at is refused, and is invited again at the address they
  sign in with, or by link.
- garam now keeps the hash of the address each user signs in with,
  which the privacy notice says.
- A hash does not stop guessing: anyone who reads the tables and has a
  candidate address can test it. It stops the tables being a list of
  addresses to read off, which is what a dump or a support query would
  otherwise hand out. A keyed hash under a server secret would close
  that too, and is left for when garam holds a secret for it.
- garam now dials out twice: to the SMTP host when it mails, and to an
  SNS host when it fetches a signing certificate or confirms a
  subscription. Neither is a caller, and neither host is taken from a
  request except within the SNS host rule.
- A mail the server accepted may still bounce later; garam answers it
  as sent and learns of the bounce only for the next invitation.

## Rejected alternatives

- **Binding an address to the first account that accepts it.** The
  first draft. Whoever held the token first, the administrator or
  anyone it was forwarded to, held the address in every organization,
  for good, against its owner.
- **An SES API client.** It would tie garam to one provider and its
  SDK for what SMTP already carries; the deployment would no longer
  change service by configuration alone.
- **An email column on the user, verified by a code.** It adds a store
  of addresses and a verification flow for one use that the providers'
  verified address already serves, and keeps the address rather than
  its hash.
- **Keeping the address on the invitation to show in the pending
  list.** It would make the invitations table a list of addresses; the
  pending list says an invitation was emailed, not to whom.
- **Keeping the invitation when the mail fails, and showing its link.**
  The administrator would then hold the token of a mailed invitation,
  which item 4 rules out; a link made instead is the same reach,
  chosen openly.

## Signs the decision was wrong

- People are refused often enough because their provider verified
  another address that inviting by address costs more than it saves.
- A mailed invitation is accepted by someone it was not meant for, and
  the report traces it to an account with no verified address.
- An organization's legitimate invitations meet the hourly bound.
- A mail service a deployment needs does not offer SMTP with STARTTLS.
