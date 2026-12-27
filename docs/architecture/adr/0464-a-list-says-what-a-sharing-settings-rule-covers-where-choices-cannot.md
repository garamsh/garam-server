# ADR 0464: A list says what a sharing setting's rule covers where choices cannot

> Status: accepted
> Date: 2026-12-28

This amends decision 2 of
[ADR-0462](./0462-a-list-answers-a-documents-rule-as-choices-and-names-the-resource-a-rule-is-on.md)
and nothing else in it.

## Context

- A share of one page alone, a page shared only to those listed and a
  bot's home each carry an `unless`, so none is choices (ADR-0427).
- A screen of rules could only call them rules written as code. A person
  set each in a sharing dialog and wrote no code.
- A list holds no text of a document's access policy, so no reader of
  it could tell what such a rule covers.

## Decision

1. **`ListPolicies` asked for bodies sends the text of a document's
   access policy that has no choices**, after every body and choices it
   already sends, while the answer has room.
2. **The platform reads that text back by writing the setting again.**
   It names the setting by the policy's stored name, takes the page from
   `resource` and the principals from the text, and answers
   `documentRule` only where its own writer gives that same text.
3. **The text goes no further.** `listIamPolicies` answers no `body` for
   a document's access policy, as before, and `documentRule` to the
   reader it answers the list to, who may read the text by
   `getIamPolicy`.
4. **`documentRule` is for reading.** The editor's choices are not
   widened: the rule is still written as code.

## Consequences

- A rule written by an older writer, whose text differs, is said as
  written as code.
- Past the 3 MiB a list holds, such a rule is said as written as code.
- A change to a setting's text changes its writer and its reading
  together, as they are one function.

## Signs the decision was wrong

- Sharing settings' rules show as written as code after a release that
  changed their text.
- Organizations reach the list's size bound with these texts.

## Options considered

- **Widen choices to say an `unless`.** The editor would offer to edit a
  rule that a sharing dialog owns, and the rule would read two ways.
- **Read the text in the policy service.** It would hold a second copy
  of the platform's writers.
- **Answer the text and let the web read it.** Every client would hold a
  copy of the writers.
