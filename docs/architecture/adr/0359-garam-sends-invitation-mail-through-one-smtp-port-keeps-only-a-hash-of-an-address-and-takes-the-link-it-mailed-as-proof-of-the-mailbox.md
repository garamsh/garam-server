# ADR 0359: garam sends invitation mail through one SMTP port, keeps only a hash of an address, and takes the link it mailed as proof of the mailbox

> Status: accepted
> Date: 2026-12-21

The owner decided that garam sends its email through Amazon SES and that
its first use is the organization invitation. This records how garam
sends, what it keeps of an address, how it hears of a bounce, and what
an emailed invitation admits. It amends
[ADR-0357](./0357-an-invitation-link-is-not-a-key-so-the-console-shows-it-with-copy-first-and-no-acknowledgement-and-keeps-the-last-one-on-the-page.md)
in where the invitation dialog puts the link; the link itself, and
everything ADR-0357 says of it, stand.

## Context

- **An account has no email address.** A user is a username, a display
  name and the providers it signed in with
  ([users.md](../users.md)); the privacy notice says garam keeps no
  email column. An invitation sent to an address therefore has nothing
  in garam to be checked against.
- **An invitation is a bearer link.** It admits whoever holds it, once,
  before it expires ([ADR-0006](./0006-invitation-tokens.md)). Mailing
  it to an address only narrows who holds it if acceptance is tied to
  that address.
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
   invitation (`invitations.email_hash`), on the binding below
   (`email_bindings.address_hash`) and on a suppression
   (`mail_suppressions.address_hash`). The address itself lives only in
   the request that creates the invitation and the mail it sends. It is
   written to no log, at any level, here or in the event endpoint.
4. **Following the mailed link is proof of the mailbox.** The first
   account to accept, or to register from, an emailed invitation binds
   that address's hash to itself (`email_bindings`, one row per
   address). An invitation emailed to a bound address admits only the
   account that holds it: any other account is refused with 403
   `invitation_other_account` and the invitation stays unspent, and
   registering a new account from it is refused the same way. The bind
   is in the same transaction as the membership it admits, so a refused
   bind leaves neither. An invitation made without an address binds
   nothing and admits whoever holds it, as before.
5. **Creating an invitation always stands; the mail is reported.**
   `Invitation.mail` is `sent`, `suppressed` (the address is on the
   suppression list, so nothing was sent) or `failed` (the server
   refused it or could not be reached). On anything but `sent` the
   console shows the link with the reason, so the administrator can
   pass it on by hand. garam does not retry.
6. **The mail is short, in Korean then English, with one button.** The
   subject is `[garam] {org} 초대 · Invitation to {org}`. The body names
   the organization and the role, not the inviter, and its one action is
   the button `초대 받기 · Accept invitation` to
   `<console>/console/invitations/<token>`, with the expiry stated. It
   is sent as `multipart/alternative`, plain text and HTML
   (`platform/internal/api/invitation_mail.go`).
7. **Bounces and complaints arrive at `POST /mail/sns`.** It is served
   by `garam serve api` on its listener, outside the specification, as
   `/metrics` is, and reached through the web app as
   `<console>/api/mail/sns`. A message is taken only if its SNS
   signature verifies (versions 1 and 2) against a certificate fetched
   over https from an `sns.<region>.amazonaws.com` host and only if its
   topic is in `GARAM_MAIL_EVENT_TOPICS`; anything else is 403. A
   subscription confirmation is confirmed by fetching its SubscribeURL,
   on the same host rule. A permanent bounce or a complaint suppresses
   the address's hash; a transient bounce is ignored. A suppression
   that fails to store answers 503 so SNS delivers it again.
   With no topic configured the endpoint is not served.
8. **The link moves under ⋯ where mail is on.** The invitation dialog
   asks for an email address and sends; "Create a link instead" under
   ⋯ makes a link with no address, and the link view of ADR-0357 shows
   it. Where mail is off, the dialog is ADR-0357's.

## Consequences

- An invitation reaches a person without an administrator copying
  anything, and one forwarded to someone else no longer admits them
  once the address has been used.
- The first account to follow a link mailed to an address holds that
  address for good: an administrator cannot move it, and a person who
  lost that account cannot accept an emailed invitation to the address
  with another. Such a person is invited by link.
- A hash does not stop guessing: anyone who reads the tables and has a
  candidate address can test it. It stops the tables being a list of
  addresses to read off, which is what a dump or a support query would
  otherwise hand out.
- garam now dials out twice: to the SMTP host when it mails, and to an
  SNS host when it fetches a signing certificate or confirms a
  subscription. Neither is a caller, and neither host is taken from a
  request except within the SNS host rule.
- A mail the server accepted may still bounce later; garam reports it
  as `sent` and learns of the bounce only for the next invitation.

## Rejected alternatives

- **An SES API client.** It would tie garam to one provider and its
  SDK for what SMTP already carries; the deployment would no longer
  change service by configuration alone.
- **An email column on the user, verified by a code.** It adds a store
  of addresses and a verification flow for one use that the mailed link
  already proves, and the privacy notice's promise of no address column
  would go with it.
- **Keeping the address on the invitation to show in the pending
  list.** It would make the invitations table a list of addresses; the
  pending list says an invitation was emailed, not to whom.
- **Refusing the invitation when the mail fails.** The invitation is
  still good and the administrator is still there; refusing it would
  make a mail outage stop invitations entirely.

## Signs the decision was wrong

- People ask to move a bound address to another account often enough
  that the binding needs an administrator's way to release it.
- A forwarded invitation is accepted by someone it was not meant for
  before the address was ever bound, and the report traces it to the
  first acceptance being the proof.
- A mail service a deployment needs does not offer SMTP with STARTTLS.
