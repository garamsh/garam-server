# ADR 0427: The policy service reads a permit or guardrail into choices, and answers them only where writing them gives the same policy

> Status: accepted, not built
> Date: 2026-12-26

garam ADR 0438 decides the browser operation. This decides what the
policy service does for it.

## Context

- The policy service alone parses an organization's Cedar (ADR-0169
  relays the text unread), and refuses a write for its syntax, the
  schema, another organization's entity and a permit's resource scope.
- An editor needs those refusals before a save, with their place, and
  needs the policy as choices.
- A Cedar scope holds one principal and one resource. A choice of
  several is written in a condition.

## Decision

1. **`CheckPolicy` is a gRPC call of the write surface**, made by the
   platform naming the writer. It stores nothing and records nothing.
   The service first asks the action on the organization that a write of
   that kind asks, read current.
2. **It runs the write's own checks**, the size and nesting bounds
   first, through the function that builds what a write stores, and
   turns each refusal into a problem with the write's own words. A
   refusal for another organization's entity is decided from the GRN
   alone, so it does not say whether the entity exists. A parse or schema error carries the
   line and column of its source span.
3. **There is one written form of choices.** One `who` or `where` is in
   the scope, `is T in` where the item is a kind inside an entity. Several are in one `when` block as alternatives, and each
   list is its own condition. Several actions are a list in the scope.
   Each `when` entry compares one context key with one value. Within
   who, the actions and where any one suffices; every entry of `when`
   must hold. A permit's
   scope always names a resource of the organization or its `Org`.
4. **A text is read by writing it again.** The service takes the choices
   the syntax tree suggests, writes them in that form, parses the result
   and compares the two trees. They are answered only where the trees are
   equal and the text holds no comment and no annotation. A construct the
   reader does not know therefore leaves no choices and never a smaller
   policy.
5. **Text from choices goes through the same comparison**: the reading
   of what was written must equal the choices given.
6. **Layout is Cedar's own formatter**, which keeps comments.
7. **The platform bounds the rate** of checks to 60 a minute for each
   person, and relays refusals as it relays a write's.
8. **These are read as choices**, each held by a test:
   - a kind of principal inside an entity, several actions and a
     resource in the organization, as in
     `permit (principal is Iam::User in Iam::OrgMembers::"…",
     action in […], resource in Iam::Org::"…");`;
   - a scope left open, or naming one entity, all in one, or a kind;
   - one action or a list of them;
   - `context.tool`, `context.site` or `context.secret` equal to a
     string;
   - the role grants an app's installation writes
     (`principal in` or `==`, one action, one resource).
9. **These are text alone**, each because the four lists cannot say it:
   - an `unless` block, such as the one a document's closed pages are
     written with, since choices have no exception;
   - a condition comparing two things, `principal.org ==
     resource.org`;
   - a pattern, `context.path like "docs/*"`.

   The console's form for a new policy starts with no text, so it has no
   starting text to keep readable; the form for a next version starts
   with the current one, which the two lists above cover.

## Consequences

- The reader can be narrow and grow one construct at a time, each with a
  test that a condition it does not know leaves no choices.
- The service gains a read that runs the parser on text not stored. The
  write's bounds hold for it.

## Signs the decision was wrong

- Policies the choices wrote are later read as text alone.

## Options considered

- **Read the tree and ignore what is not understood.** A policy would
  be drawn as less than it says.
- **Several policies for several principals.** One save would be several
  writes that can half fail.
