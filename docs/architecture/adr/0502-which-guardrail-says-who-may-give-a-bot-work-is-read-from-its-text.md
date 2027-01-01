# ADR 0502: Which guardrail says who may give a bot work is read from its text

> Status: accepted, built
> Date: 2027-01-02

Append-only: once merged, the body below is not rewritten. A fact later
found wrong is corrected in an appended note, not edited out; a revised
decision is a new ADR that supersedes this one.

It supersedes
[ADR-0475](./0475-a-bots-run-is-a-row-garam-makes-that-says-who-asked-and-whether-outside-words-are-in-it-and-one-rule-over-the-inbox-starts-a-clusters-bot.md)
in part: in decision 12, that `bot_work_settings` keeps the GRN of the
guardrail.

## Context

- The guardrail the screen writes names the bot in its text, and the
  text says whether it is the screen's form.
- A GRN kept apart disagrees with it: a bot declared again loses the
  row and keeps the rule, and a choice that fails on the way keeps a
  row for a rule that is not there.

## Decision

1. **A guardrail is the screen's for a bot where its text is what the
   screen writes for that bot.** Nothing else keeps which policy it is.
2. **One such guardrail that is active is the choice.** With drafts
   alone everybody may, and the next choice writes over one. With more
   than one active, who may give work is answered as written by hand.

## Alternatives rejected

- **Keeping the GRN and reading the text where none is kept.** Two
  answers to one question, and the kept one is wrong where they differ.

## Consequences

- A guardrail somebody writes where policies are, in the screen's own
  form, is the screen's.
- A guardrail of the screen whose text is changed by hand bears as any
  rule written by hand, and `updateBotWork` does not change it.
