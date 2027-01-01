# ADR 0487: A member is added on one page, which shows the invitation link it made until the page is left

> Status: accepted; supersedes
> [ADR-0357](./0357-an-invitation-link-is-not-a-key-so-the-console-shows-it-with-copy-first-and-no-acknowledgement-and-keeps-the-last-one-on-the-page.md)
> in where the link is shown, closed and kept (its decisions 1 to 3);
> amends
> [ADR-0359](./0359-garam-mails-an-invitation-through-one-smtp-port-keeps-only-hashes-of-addresses-and-admits-it-only-to-the-account-whose-verified-sign-in-address-it-is.md)
> decision 9 and
> [ADR-0354](./0354-the-consoles-menu-lists-the-desktops-four-first-one-button-makes-a-bot-or-registers-a-cluster-settings-fold-the-rest-and-an-empty-part-is-left-out.md)
> decision 3
> Date: 2027-01-01

The owner (sauce) drew the console's Add member form: one page for both
kinds of member, a person or a bot, the bot chosen by its role.

## Context

- **A person and a bot were added in two places.** A person was invited
  in a dialog over the members page, and a bot was made on
  `…/agents/new`.
- **ADR-0357 places the link in that dialog** and keeps the last one
  behind a button beside Invite. With one page for adding a member there
  is no dialog to close and no second place to offer the link from.

## Decision

1. **A member is added on `…/members/add`**, whose Person side invites
   and whose Bot side makes a bot where a cluster of the organization
   hosts bots. The members header's one action opens it.
2. **The invitation link is shown on that page**, with the role it
   admits as and its own Copy, and no acknowledgement. The press that
   makes the link copies it as well; where the browser refuses, the link
   is there to be copied or selected.
3. **The page holds the last link it made until it is left**, through a
   look at the Bot side. It is held in the browser's memory alone, never
   in a URL or client storage, and the members page offers none.
4. **Where mail is on**, the Person side asks for an address and sends,
   and "Create a link instead" under ⋯ makes a link with no address,
   shown the same way.
5. **`…/agents/new` opens the Bot side** where a cluster of the
   organization hosts bots. What it asks elsewhere stands as ADR-0354
   decision 3 has it.

That the link is no secret revealed once, which ADR-0357 decides, stands.

## Consequences

- Adding either kind of member starts at one button.
- A link is lost once the page is left, so an administrator who did not
  keep it revokes the invitation and makes another.

## Rejected alternatives

- **Keeping the invitation dialog beside the form.** The members header
  would offer two ways to add a member, one of them for one kind.
- **Carrying the link back to the members page.** It would have to
  outlive the page that made it, in a URL or in storage, which the rule
  on where the token may appear forbids.

## Signs the decision was wrong

- Administrators leave the page before handing the link over and revoke
  and remake invitations often enough that garam answering a pending
  link again is wanted.
