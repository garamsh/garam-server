# ADR 0257: An organization asks a member to create a bot, and an acceptance creates it as the organization's own agent

> Status: accepted
> Date: 2026-12-13

Drafted for #2780. The number is reserved by no issue: 0257 is the next
free one on `dev`, and 0254 belongs to the open pull request #2789.

## Context

- **What the owner decided**
  ([#2481](https://github.com/garamsh/garam/issues/2481#issuecomment-7654545498),
  point 3). An organization puts a bot in by two ways, and one is to ask
  a person to create it, by request and acceptance. Only a SOUL passes,
  and the person and the organization both read it first. The bot that
  comes of it is the organization's, kept when its creator leaves; the
  bot is a principal of its own with its own mailbox, workspace and keys
  (points 1 and 4).
- **What ADR-0251 left.** Its decision 13 says the bot an organization
  asks a person to create is not a registered bot and is the subject of
  #2780. A registered bot is a record the member hands over and takes
  back with them (ADR-0251 decision 1); this one is neither.
- **What an agent is.** An agent is an identity of an organization with
  an address its queue is read at and an execution row whose lineage
  keys are issued in (ADR-0012, ADR-0080); it is never a member
  (ADR-0014). That is the shape the decision asks for: a principal that
  belongs to the organization and to nobody in it.

## Decision

1. **A request is a record of its own,
   `platform/internal/botrequest`, table `bot_creation_requests`.** It
   holds the organization, the member asked, the administrator who
   asked, the name and the SOUL asked for, a state, the agent an
   acceptance created, and when it was made and decided. It is neither a
   registered bot nor an agent.
2. **Four states: `asked`, `accepted`, `refused`, `withdrawn`.** An
   administrator asks (`requestBotCreation`) and may withdraw while the
   request is asked (`withdrawBotCreationRequest`). The member lists
   what was asked of them in every organization
   (`listMyBotCreationRequests`) and accepts
   (`acceptBotCreationRequest`) or refuses (`refuseBotCreationRequest`).
   An answer is final: the other three states take no further step and
   answer 409.
3. **The SOUL is written once.** It cannot be revised. What the
   administrator wrote is what the member reads and what is accepted, so
   no version has to be named as in ADR-0251; to change it the
   organization withdraws and asks again. The organization reads it in
   its own list, the member in theirs, before any answer.
4. **Asking is `iam:bot.request`,** held by the owner and admin roles,
   on the organization. It covers asking, listing the organization's
   requests and withdrawing. The member's answer asks no organization
   role: the request is theirs, and a request that is not theirs, or of
   an organization they have left, is not found.
5. **Accepting creates the bot as an agent of the organization, in the
   transaction that records the acceptance.** The agent row, named as
   asked, and its execution row in a fresh lineage holding no
   credential are written with the state change, so a request is
   `accepted` exactly when its agent exists. The GRN is drawn by
   `agent.NewGRN`. The bot's address is its GRN, which is its own
   mailbox; its keys are issued to it alone, by the lifecycle
   authority, once a host enrolls it (#2794). Nothing of the member is
   copied or linked: no owner is recorded on the agent.
6. **It is the organization's and is kept.** The request's person and
   requester carry no foreign key, so a person who leaves or is removed
   takes neither the agent nor the record of how it came about. A
   request is offered only to a current member: once the person has
   left, listing and refusing find nothing (not found) and accepting
   finds nothing either, and the SOUL, which is the organization's text,
   is no longer read by them. The organization still lists it and may
   withdraw it. Membership is held `FOR UPDATE` until an answer commits,
   so a removal cannot fall between the check and the acceptance.
   **Expiry.** A request lapses 30 days after it was made. `lapsed` is
   read from the clock and never stored; a lapsed request is not
   counted toward the cap and neither accepted, refused nor withdrawn
   (409), and the organization asks again. A person who rejoins within
   the 30 days finds the request waiting again.
   **The requester is not rechecked at the answer.** The organization
   asked, not the administrator: the request is the organization's, an
   acceptance creates the organization's own agent, and any current
   owner or administrator may withdraw it, which is the control a
   demoted requester's request is left to. Rechecking `iam:bot.request`
   at the answer would make the request depend on one person's role.
7. **Listed as the organization's.** Every request carries
   `ownedBy: organization`, and an accepted one names the bot, so the
   organization's list shows each such bot beside its SOUL and who made
   it. The agent's own listing is unchanged.
8. **The answer waits for the policy service.** Inserting an agent
   raises a mark (ADR-0165), so `acceptBotCreationRequest` waits for
   it; asking, refusing and withdrawing raise none.
9. **Bounds.** A name is a valid agent name, at most 100 characters; a
   SOUL is 1 to 65536 characters of text with no NUL; a member holds at
   most twenty unanswered, unexpired requests from one organization,
   refused with 429; an organization lists the newest thousand.
10. **Screens.** platform-web lists the organization's requests and sends
    one (`/console/orgs/{org}/registered-bots/requests`), worded in English and
    Korean from the ADR-0256 catalogue. The member's side is on the
    desktop and is #2794.

## Consequences

- The SOUL is stored on the request and is not yet applied to the bot:
  the host that enrolls it reads it from the member's list, which is
  part of #2794.
- Until #2794 no client of the person's side exists in the desktop; the
  routes are complete and tested.
- An acceptance creates an agent no operator or host holds. Such an
  agent is already a legal state: it is what a created agent is before
  it is assigned.
- A member can be asked many times over by different organizations;
  nothing links those requests, which is intended.

## Signs the decision was wrong

- Organizations need to revise a SOUL while the member reads it, which a
  withdrawal and a new request make wasteful.
- The enrollment of an existing, unassigned agent (#2794) needs a
  record of the person who accepted, which the agent does not hold.
- Listing the bot as the organization's needs a field on the agent's
  own listing rather than on the request.
