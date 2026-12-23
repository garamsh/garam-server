# ADR 0411: A bot reads another's availability by what it may read of that bot, and the policy service is moved before the API

> Status: accepted, built; supersedes in part ADR-0197 (decision 6's
> resource, where a bot is the caller)
> Date: 2026-12-23

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

## Context

- ADR-0197 decision 6 lets a bot read another's availability at the
  machine route where the policy service permits `iam:bot.read` on their
  organization. It was asked there because that action could be decided
  on the organization alone.
- With contacts, `iam:bot.read` and `iam:message.send` are decided for a
  bot on another bot
  ([ADR-0394](./0394-garam-answers-an-organizations-contacts-from-its-own-rows-matches-them-by-letter-pairs-in-the-platform-shows-only-what-the-policy-service-permits-and-keeps-a-teams-mail-in-one-table.md)),
  and one a bot may not write to is answered as not there
  ([ADR-0409](./0409-a-contact-is-matched-and-placed-by-the-teams-its-caller-may-read-and-a-bot-it-may-not-write-to-is-not-found.md)).
  A bot kept from another by a policy on that bot could still learn from
  its availability that it is there.
- A policy service of an earlier schema does not decide those two
  questions for a bot, and the API reads what is not decided as a
  denial.

## Decision

1. **The machine route asks `iam:bot.read` on the bot whose availability
   is read.** The refusal stays 404. A person's route goes on asking on
   the organization.
2. **The policy service is moved before the API in an upgrade, and after
   it in a rollback.** The API does not tell an earlier schema's refusal
   from a denial: code that did would have to permit what no policy
   decided.

## Rejected alternatives

- **Asking on both the bot and the organization.** An organization that
  permits one bot to read one other would have to permit it to read
  all.
- **An API that asks the earlier way when the schema is the earlier
  one.** It would keep a second way to decide who may write to whom,
  for the length of one rollout.

## Consequences

- An API of this decision before a policy service of an earlier schema
  answers a bot's mail to another bot 404.
- The chart rolls the two out together. A deployment that cannot take
  that answer meanwhile moves the policy service in an upgrade of its
  own.

## Signs the decision was wrong

- A later change of the schema takes something away that the API before
  it asks. Then neither order is without a gap, and the two need a
  version they agree on.
