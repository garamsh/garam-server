# ADR 0336: A to-do's accountable is a participant, a person or a bot, the assignee by default

> Status: accepted
> Date: 2026-12-17

Drafted for #2916, under #2886, whose discussion the owner settled on
2026-12-14: the accountable may be a person or a bot, and the default
is the assignee. It supersedes in part ADR-0294 decision 2 and ADR-0295
decision 6, both of which rested on a bot never being accountable.

## Context

ADR-0294 decision 2 kept a person answerable for every to-do: the
accountable is never a bot, and where a write names none it is the
assignee where that is a person, else the writer, so a to-do given to a
bot keeps a person answerable. ADR-0295 decision 6 then gave the bot's
owner that answer for the to-dos a bot writes, since a bot is never
accountable. The owner set a different rule for #2916: a to-do may keep
a bot accountable, and the accountable defaults to the assignee,
person or bot alike. The old rule had a bot's to-dos answered by a
person the bot never chose; the new one lets a bot answer for what it
is given, and leaves accountability editable as it was.

## Decision

1. **A to-do's accountable is a participant:** a person or a bot,
   named as ADR-0294 decision 1 names its attendees — a GRN on the
   platform, a participant ID on the PC. A write that names no
   participant of the space is refused.
2. **The assignee answers by default:** where a write names no
   accountable it is the assignee, a person or a bot alike; where the
   to-do is assigned to no one, the writer. A write that reassigns and
   names no accountable follows the new assignee. This replaces
   ADR-0294 decision 2's default and ADR-0295 decision 6: a bot's own
   write keeps its assignee accountable, or its owner where it names no
   assignee, as a person's write does, and a personal space's store no
   longer pre-fills the owner.
3. **Mine is unchanged:** my to-dos are the ones not done that I am
   assigned or accountable for, as ADR-0294 decision 5 has them, and a
   bot's mine works the same. Only who the accountable defaults to
   changes: a to-do given to a bot with no other word is the bot's.

## Consequences

- A bot can answer for a to-do it is given: the runs and the
  accountable name the same participant, and the owner stays answerable
  only where they chose to be.
- Reassigning a to-do to someone moves the accountability with it
  unless the write names one, so an answer left behind by the old
  assignee does not outlive them.
- The screens follow the assignee in the accountable field, and the
  hint beside it says the one the to-do is assigned to answers for it.

## Signs the decision was wrong

- If people keep naming a person accountable for to-dos they hand to
  bots, the default is friction rather than the answer, and the
  owner's rule in #2886 was read as coverage when it was trust.