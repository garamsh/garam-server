# ADR 0319: A Cowork page is asked of a bot as a Markdown file of the owner's chat, and an organization's server decides first whether the bot may read its page

> Status: accepted
> Date: 2026-12-15

Drafted for #2865 and #2827, under #2460. Documents became Cowork
pages in
[ADR-0300](./0300-documents-become-cowork-pages-canvases-and-drawers-keeping-their-ids-and-history-and-the-documents-screens-go.md),
so the document screen's Ask a bot is the Cowork page screen's.

## Context

The owner wants to ask a bot of their PC about a page. A personal page
is this PC's; an organization's page is its server's, and #2481 holds
that an organization's data is decided by the organization's server,
the desktop holding only the scoped session. The platform answers
whether a bot may take an action on its PC
([ADR-0248](./0248-the-policy-service-decides-what-a-bot-does-on-its-pc-with-the-bot-as-principal-and-the-thing-it-does-it-on-as-context.md)),
but no call answers whether a bot may be handed one of its pages.
Cowork has no per-drawer access rule: `iam:document.read` on the
organization is the one rule that decides who reads a page
([ADR-0287](./0287-an-organization-keeps-its-cowork-as-a-tree-of-typed-nodes-in-drawers-with-a-trash-a-memory-and-a-history.md)).

## Decision

1. **The page goes as a file of the owner's chat.** The desktop's
   `internal/documentask` exports the page to Markdown
   (`document.Export`, ADR-0299) and sends the owner's question to the
   bot with that file attached through `SendMessageWithFiles`. That send
   passes the PC's rule table, which writes it to the bot's record as
   every send of the owner's chat
   ([ADR-0258](./0258-a-registered-bot-is-a-second-local-bot-seeded-with-the-soul-alone-and-a-local-rule-table-writes-every-cross-bot-open.md));
   nothing else is recorded and no migration is made. A file over
   10 MiB, a node that is not a page, one in the trash or a memory and
   an empty question send nothing.
2. **A personal page goes to a personal bot alone.** A bot this PC
   holds a registration of, in any state, is refused, and so is a
   lookup that fails.
3. **The platform answers whether a bot may read an organization's
   page.** `POST /v1/orgs/{org}/cowork/nodes/{node}/bot-read-checks`
   (`checkCoworkBotRead`) needs the caller's `iam:document.read`; a
   node not in that organization is 404. With `bot`, a bot the
   organization declares or holds an active registration of (by the
   registration's slug, as `checkBotPermissions` reads it, ADR-0259),
   it asks the policy service `iam:document.read` with the bot's GRN as
   the subject, the organization as the resource and `Probe` set; any
   other bot is 404. Without `bot` the bot is the caller's personal bot
   acting for them, which reads what the caller reads, so it is allowed
   without another question. A node in the trash or a memory is denied
   to any bot. The answer is `allow` or `deny` and never the policy
   that decided; it is the decision when asked, recorded nowhere. A
   policy service that cannot answer is 503.
4. **The desktop asks first and sends only on allow.** For an
   organization's page, a bot registered with another organization, or
   one whose registration is not active, is refused on the PC; a bot
   registered with this organization is asked about by its slug and a
   personal bot by no bot. A deny ends with the organization's refusal,
   and a server that cannot be reached ends with nothing sent: the
   desktop never falls back to sending, and never decides an
   organization's rule itself. On allow it exports the page through
   the organization's export route, as the person, and sends it as in
   item 1.
5. **The page screen has Ask a bot.** A page outside the trash and the
   memory has Ask a bot beside Share in both spaces; the dialog lists
   this PC's bots, takes a question and says a refusal in the
   person's language.

## Consequences

- The organization's policy narrows which registered bots are handed
  its pages with a forbid on `iam:document.read` for those bots.
- What the bot does with the file once it has it is the bot's own
  record's, as any file of the owner's chat.
- A decision is not kept: a page asked twice is checked twice.
