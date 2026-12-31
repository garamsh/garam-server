# ADR 0383: A conversation is held to the first and last character of its words, its place is sealed in its first comment's row, and a comment asks who reads before it is written

> Status: accepted; builds ADR-0379 of garam; superseded in part by
> [ADR-0467](./0467-a-task-and-the-inbox-are-rows-of-the-base-sealed-of-their-own-each-table-has-one-owner-and-an-organizations-tasks-are-moved-once-with-the-pages-left-as-they-are.md)
> (a notice is an event a service tells; not built)
> Date: 2026-12-22

Drafted by the worker building #169. ADR-0379 of garam says what a
conversation on a Cowork page is, how its words are found, who may do
what and whom it tells. It leaves open how this server stores a place,
what carries one over a page's edits, and how a comment that tells
others asks the policy service about them.

## Contents
- Context
- Decision
- Rejected alternatives
- Consequences
- Signs the decision was wrong

## Context

- **Comments were a flat list.** `cowork_comments` held a body, sealed
  since ADR-0379, and nothing said which words it was about.
- **A page's text is a Yjs state, a copy's is a string.** The state
  names each character by its client and clock. A copy is replaced
  whole, and keeps no history.
- **No transaction waits for the policy service** (ADR-0373). A comment
  is written under its page's row lock, and whom a reply tells is known
  only from the rows read under it.

## Decision

1. **The rules are called, not written again.** `lib/cowork` of garam
   checks a comment, finds its words and carries offsets. This server
   stores what those functions take and answer.
2. **On a page a place is two characters.** It keeps the Yjs IDs of the
   first and of the last character of the words. The words start before
   the first and end after the last, so what is typed at an edge stays
   out and what is typed between them is in. A character that was
   deleted answers where it stood. All the places of a page are read in
   one walk of its state.
   - A page nobody has written in the editor is given its state as its
     first writer gives it one, which is not a version.
   - Words found again by their quote are held to anew when the
     conversation is read. This moves neither the page's version nor
     the revision of its comments.
3. **On a copy a place is two offsets.** Both writes of a copy's body,
   its owner's and a recipient's, carry them in their own transaction.
4. **`at` in an older version is carried as a conversation begun then
   would have been.** The words are held to in the page as it was at
   that version and looked for in the latest. Where they were changed
   since, the answer is `cowork.place_gone`, and never the same words
   elsewhere. `at` says nothing where the words did not stand at it,
   where the version is not to be had any more, and for an older
   version of a copy.
5. **A conversation is its first comment's row.** `thread_id` names it,
   and it alone has the place, who resolved it and the deleted mark. A
   deleted first comment is emptied, and goes with the last reply.
   - The place is one sealed value of `cowork_comments`, under the same
     key version as the body, so the two are always written together.
     Its bytes count to the page and to the copy.
6. **`comments_revision` moves once with each change** to what is said
   on a page or a copy. A change that changes nothing moves nothing: a
   body written as it is, a conversation resolved that is resolved.
7. **A comment is written again for those it was not asked about.** The
   store works out whom a comment tells under the page's lock. Where it
   has no answer for one of them it writes nothing and says whom. The
   API asks the policy service and calls again, four times at most,
   and then answers a conflict.
   - A person is asked about alone, and a registered bot with its
     owner, as its notices are read. One that is not active reads
     nothing.
   - A copy's readers are its owner and its recipients, which its rows
     say.
8. **A comment tells at most 50 it mentions.** Those past them are
   answered in `unreached`, with those who may not read the page and
   what names nobody.
9. **A bot's mention asks `iam:message.send`.** The action applies to a
   bot, so for a mention of a bot it is asked on that bot, and for one
   of a person on the bot that writes. A delegated token needs it in
   its scope too. A bot deletes what others said only with
   `iam:document.manage` in that scope.
   - Changing a comment, resolving and reopening ask
     `iam:document.read` beside `iam:document.comment`, before anything
     is written, since the answer holds the comment, which another may
     have written. Beginning a conversation on some words asks it too,
     since whether it is refused says whether the page holds them.
     Beginning one on the page, replying and deleting answer nothing
     another said, and do not ask it.
10. **What a comment no longer says is told no longer.** A mention
    taken out of a reply becomes `replied` for who wrote in the
    conversation, and is taken back from anyone else. A deleted comment
    takes its notices with it.

## Rejected alternatives

- **Keep Yjs's encoded relative positions.** They say the same, in a
  form only that library reads, and hold to the gap beside a character:
  one that is garbage collected loses its side.
- **Offsets for a page too.** Every live update would have to carry
  every place, in the transaction each keystroke waits for.
- **The place in a table of its own.** It would be sealed and rotated
  on its own, and a conversation would take two rows to open.
- **Ask about everyone in the conversation first.** It takes no second
  write, and someone who replies between the question and the write
  would be told unasked or not at all.
- **Ask inside the transaction.** The page's writers would wait for the
  policy service.

## Consequences

- Migration `000188` makes each comment there is a conversation about
  its page. An API process of the release before names no conversation,
  so its comments are refused while it runs beside a newer one;
  ADR-0379's upgrade stops every older process first.
- Going back asks for `garam cowork unseal` first. It drops the places,
  who resolved what and the first comments that were deleted.
- A comment on a busy page may be written twice.
- Reading a page's conversations locks the page's row for the read.
- The Yjs state of a page is opened for each list that has a place.

## Signs the decision was wrong

- A conversation is drawn on words its writer did not choose.
- Listing the conversations of a long page takes longer than reading
  the page.
- Comments answer a conflict in a conversation many write in.
