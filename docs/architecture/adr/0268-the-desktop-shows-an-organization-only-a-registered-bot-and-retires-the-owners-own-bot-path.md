# ADR 0268: The desktop shows an organization only a registered bot, and retires the owner's own-bot path

> Status: accepted; amends ADR-0225 decisions 1, 3 and 7 and ADR-0249 decisions 1, 2 and 4
> Date: 2026-12-13

Decided for garamsh/garam#2799, which ADR-0257 and ADR-0258 left. The
direction is the owner's in
[#2481](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498)
point 1 and the registered-bot decisions of ADR-0251 and ADR-0258: the
only bot an organization sees of a PC is a second bot made from a SOUL.

## Context

- ADR-0258 removed the default representative, so a joined organization
  is shown no bot until the owner puts one there. Two paths still let
  the owner do that with the bot they already run:
  `OrganizationService.SetRepresentative`, which makes one of the
  owner's own bots the PC's face to an organization with its inbox, and
  `OrganizationService.SetRegistered`, which ticks any of the owner's
  own bots into the organization's members.
- A registered bot is a different thing (ADR-0258): a second local bot
  that holds the SOUL the owner offered and nothing else of the owner's
  bot, with a workspace, an inbox and a credential of its own. The
  owner's own bot, with its memory and its mail, is never shown to an
  organization.
- The mockup-8 decision (#2460) puts an organization's Bots in the
  organization space as registered bots, waiting ones and the bot an
  organization asked a person to create (ADR-0257).

## Decision

1. **No screen or binding shows an organization one of the owner's own
   bots.** `OrganizationService.SetRepresentative` and
   `OrganizationService.SetRegistered` are removed with their
   bindings; no binding of the page can tag or untag a bot. `organization.Service.SetRepresentative`, the repository's
   and `Joined.Representative` and `Joined.Chosen` go with them. The
   page's Organizations tab of a bot's screen, which listed the owner's
   own bot beside an organization, is replaced by the offer of a bot to
   an organization (#2798).
2. **A bot is shown to an organization only when it is registered with
   it.** `organization.Service.Showing` answers the organizations a bot
   is registered with. `Joined.Registered` lists the registered bots of
   an organization. The registration handshake itself, which tags a
   registered bot when it is made, is the core's own use of the service's
   internal `Tag` and `Untag`, which are the handshake's and are not
   bound to the page.
3. **The old tags and the stored choice are cleared.** Migration
   `0040_retire_representative.sql` deletes every `organization_bots`
   row that no active registration backs, so the owner's own bots,
   which the retired tick had shown to an organization, no longer show
   as that organization's bots, and sets `organizations.representative`
   to NULL. The bots themselves are untouched. SQLite cannot drop a
   column that carries a foreign key without rebuilding the table and
   everything that references it, so the column stays and nothing reads
   it. The migration is tested on rows shaped like the old ones: an
   owner's bot shown to two organizations, an active registered bot and
   an ended one.
4. **`orgpolicy` asks about registered bots alone.** It already did
   (ADR-0259): the rule table asks the organization of an active
   registered bot and of no other. Nothing in it read the
   representative.

## Consequences

- An owner who had shown a bot of their own to an organization finds it
  no longer shown. To be in an organization the bot is offered by its
  SOUL, which makes a second bot there.
- Ending a registration (`RegisteredBotService.End`) removes the
  registered bot from the PC, as ADR-0258 decides. The owner's own bot
  is not touched.
- The `registered` list of a joined organization is read by the core
  and no longer written from the page.

## Signs the decision was wrong

- Owners ask to show a bot of their own, with its memory, to an
  organization; the answer is a new decision, since it crosses what
  ADR-0258 keeps apart.
- The unread `representative` column is meant to confuse a reader; a
  table rebuild that drops it is then worth its cost.
