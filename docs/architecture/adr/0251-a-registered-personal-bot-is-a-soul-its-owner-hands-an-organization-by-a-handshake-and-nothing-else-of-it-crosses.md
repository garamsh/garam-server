# ADR 0251: A registered personal bot is a SOUL its owner hands an organization by a handshake, and nothing else of it crosses

> Status: accepted; superseded in part by
> [ADR-0351](./0351-a-bots-owner-holds-a-role-on-the-bot-and-a-bot-works-through-a-role-a-person-can-hold-and-no-permission-reads-ownership.md)
> (decisions 4 and 5: the owner reaches the registration and the SOUL
> through the bot-owner role on the bot); amended by
> [ADR-0388](./0388-a-bot-mails-another-bot-of-its-organization-by-the-registered-bots-mail-routes-on-a-cluster-too-and-a-cluster-bots-token-may-comment.md)
> (decision 8: bots mail bots, and a declared bot holds mail);
> decisions 3, 5 and 10 superseded by
> [ADR-0393](./0393-a-bot-seat-is-a-row-of-its-own-whose-terms-are-kept-by-version-and-whose-bot-is-a-registration-and-leaving-ends-a-registration-instead-of-deleting-it.md)
> (a seat both sides agree to; leaving ends a registration)
> Date: 2026-12-13

Drafted for #2501, part 1 of 3 (the platform model and routes), and
rewritten against
[#2481](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498)
and its [addition](https://github.com/garamsh/garam/issues/2481#issuecomment-7654670161).
Reserves no number in the issue: 0251 is the next free one on `dev` and
in the open pull requests.

## Context

- **What ADR-0225 and ADR-0249 said.** A PC joins an organization and
  registers its representative bot and personal bots with it. The
  organization mails them, cannot wake, create or change them, and its
  mail lands in the desktop's inbox. Ending a registration is the
  owner's. What garam holds of a registered bot was left to #2501
  (ADR-0225 decision 7, ADR-0249 decision 4).
- **What the owner decided since** (#2481, 2026-12-13). Mail, workspace
  and keys belong to a principal, not to an organization. Registering
  a personal bot hands the organization its SOUL and nothing else,
  and both sides see the SOUL before the handover. A bot the
  organization asks a person to create is a separate principal and
  organization-owned (#2780). A registered bot is its registrant's and
  leaves with them; what it did for the organization stays with the
  organization. A registered bot never opens its owner's mailbox or
  workspace. Isolation is shown, as "isolated" or "on this PC as is",
  and never blocks a registration. A bot that runs on a member's PC can
  be opened by the PC's owner and their personal bot, and the
  organization is told so before it accepts; a bot on a cluster is
  entered only by the organization's administrators. A desktop keeps a
  fixed local rule table of what each bot may do (#2781), and the
  organization's own data is always checked by the organization's
  server.
- **What the first form of this ADR got wrong.** It registered a
  desktop's whole set of bots with one representative, took the
  desktop's local identifiers, and delivered organization mail into the
  owner's own desktop inbox over the owner's session. That makes the
  owner's session the bot, hands over more than a SOUL, and lets the
  organization's mail reach the owner's mailbox.

## Decision

1. **A registered bot is a record of its own,
   `platform/internal/registration`.** It is not an agent record and
   not a declaration: an agent is provisioned by an operator and kept
   out of the members (ADR-0014), a declaration is what an instance
   applies, and a registered bot has neither. garam draws its GRN,
   `grn:<org>/iam/bot/reg-<hex>`, in the identifier space bots of an
   organization share (ADR-0203 decision 4). The record holds a name,
   its owner, a state, who started it, where it runs, its isolation,
   the SOUL text and the SOUL's version, and when it was made, decided
   and ended. It holds nothing else about the bot: no desktop, no local
   identifier, no kind, no memory, no key.
2. **There is no single representative.** The record has no kind
   column, and nothing requires that a desktop's set have exactly one
   representative. A person registers any bot by
   itself, up to fifty open and two hundred in all in one organization.
   The organization addresses a registered bot, never a desktop.
3. **A registration is a handshake with four states:** `requested`,
   `invited`, `active`, `ended`.
   - The owner **requests**: `requestBotRegistration` records the offer
     as `requested`, started by the owner, with the SOUL and its
     version 1. The owner may replace the SOUL while it is requested
     (`reviseBotSoul`), which raises the version. An administrator
     reads the SOUL (`getBotRegistration`) and **accepts** with
     `approveBotRegistration`, naming the version read; a later
     version is refused with 409, so what is accepted is what was read.
     Refusing is `endBotRegistration`.
   - The organization **invites**: `inviteBotRegistration` names a
     member and a name and records it as `invited`, started by the
     organization, with no SOUL. The owner **answers** with
     `answerBotInvitation`, attaching the bot's name, SOUL, place and
     isolation, and it becomes `requested`, as if the owner had asked;
     an administrator then accepts or refuses it as above.
   - Either side **ends** it: the owner or an administrator calls
     `endBotRegistration`.
4. **Accepting is its own action, `iam:bot.register`.** It is held by
   the owner and admin roles of an organization, on the organization.
   Inviting, accepting an offer and listing every registration ask it.
   Reading a registered bot stays `iam:bot.read`, which every member
   holds, and lists the active ones only. A member lists their own
   registrations in every state and reads their own SOUL.
5. **Only the SOUL crosses, and both sides read it first.** The
   owner and the organization's administrators read the SOUL of a
   `requested` registration before it is accepted; no other member
   does, and to them the registration is not found. This holds for an
   invitation too: an invitation holds no SOUL, since it names a member
   and not a bot, so the owner's answer attaches it and moves the
   registration to `requested`, and it becomes `active` only when an
   administrator accepts the version they read. Nothing is handed over
   that the organization has not been able to read first.
6. **Where it runs is recorded and shown before acceptance.**
   `runsOn` is `member_pc` or `cluster`, set by the owner with the
   offer and returned by every list. For a bot on a member's PC the
   record answers `notice`: "runs on a member PC; the PC owner and
   their personal bot can open it", so the organization reads it
   before it accepts and not afterwards. A bot on a cluster is entered
   only by that organization's administrators. This is a statement
   the organization reads; garam.sh enforces nothing on the PC.
7. **Isolation is shown and never refuses.** `isolation` is `isolated`
   or `on_this_pc`, set by the desktop with the offer and changed by the
   owner with `setBotIsolation` while the registration is requested or
   active. No state, route or limit depends on its value.

   A change of place is shown to the organization as a change, and the
   organization is not asked again. Where the bot runs is changed with
   `setBotRunsOn`, on the same terms. While the registration is
   `requested` a change of either raises `soulVersion`, so the
   administrator accepts what they read and a stale approval is
   refused with 409. Once `active` a change stamps `placeChangedAt`,
   which every read of the registration returns and a change to the
   value already held leaves alone; the state stays `active`. The
   trace of who opened what and when it changed on the PC is #2781.
8. **Mail goes to an active registration and no other.**
   `sendRegisteredBotMail` stores a member's mail, authorized as
   `iam:bot.read`, for an `active` registration; any other state is
   refused with 409. A bot holds at most a thousand mail it has not
   taken, refusing more with 429. Mail is plain text up to 65536
   characters, and a name, a body or a SOUL holding a NUL character is
   invalid.
9. **The owner cannot read the registered bot's mailbox from garam.sh.**
   Other principals' data is read through checked APIs only, and no
   route here grants the owner the mailbox of the bot they registered:
   the owner's session is not the bot's credential. The mail table, with
   its waiting, taking and answering, is kept and tested at the store,
   and nothing yet reads or answers it as the bot. The bot's own
   credential, and the routes that read and answer as it, are #2775.
   The routes that let the owner's session list, take and answer a
   desktop's mail are removed, and so is organization mail in the
   owner's hub inbox.
10. **Ending keeps the record and its mail.** `endBotRegistration`
    sets the state `ended` and its time; the record, the SOUL and the
    mail stay with the organization, which is where what the bot did
    for it belongs. Ending twice changes nothing, and an ended
    registration takes no mail and takes no change of place. The
    owner reads only that it ended, together with the record and the
    SOUL, which is their own text; the mail is not theirs to read, and
    after the end nobody reads the bot's replies, an ex-member
    included, because a person reads replies only while the
    registration is active and they are still a member. Removing the
    registrant's membership differs from ending: it deletes their
    registrations and their mail with it, as it always has, where
    ending keeps both.

    The mailbox is capped per bot (a thousand untaken, 429), so a
    member can fill a bot's mailbox with mail it does not take. That
    exposure is accepted: the cap bounds it, and ending the
    registration clears it for the organization.
11. **One-way, and the organization checks its own data.** A
    registered bot is never given its owner's mailbox or workspace.
    Which organization data a registered bot may reach is decided by
    the organization's server on each request, whatever a PC's local
    table says; the PC's fixed rule table (#2781) decides what the
    desktop lets a bot do on the PC.
12. **Access traces wait.** The organization is to see that the owner
    or their personal bot opened a registered bot's mailbox or chat.
    The table and the route that writes it wait for #2775, which is the
    first change that lets any principal open that mailbox, and for the
    desktop's side of the trace, #2781. This ADR adds neither and
    stubs neither.
13. **The org-requested bot is not this table.** A bot the organization
    asks a person to create is a principal of its own, organization-
    owned and kept when its creator leaves: #2780. `registered_bots`
    holds only a bot a member's own principal hands over.

## Consequences

- Nothing in the organization can wake a registered bot: there is no
  route that does (ADR-0249).
- The desktop's side (offering a bot, showing the handshake, reporting
  isolation, a separate bot of its own) is #2776 and part 2 of #2501,
  stopped; until it exists no desktop calls these routes. Binding the
  registered bot to the organization's policy is #2777, path isolation
  on the PC #2778, and showing isolation #2779.
- A registered bot has no credential, so garam.sh holds mail for it
  that nothing reads yet; the unread mail is bounded by decision 8.
- An organization that is deleted takes its registrations and their
  mail by the same cascade as its members.

## Signs the decision was wrong

- Organizations need to invite with a draft SOUL of their own, which
  an invitation does not carry.
- A registered bot needs the agent queue's guarantees, such as a
  lease or a signed sender the bot verifies alone.
- The organization needs to give a registered bot a policy as it does
  an agent, which a record apart from the agent domain would
  duplicate.
