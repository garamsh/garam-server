# ADR 0508: A task's page is written once and its line is asked of the page at every read

> Status: accepted, built; garam's side of garam ADR-0521 decisions 10 to
> 13
> Date: 2027-01-03

## Context

- garam ADR-0521 lets whoever reads a page see the line of a task made in
  it, and nothing more of the task.
- A task's title, assignee, helpers, status and due date are in its
  sealed head. Its links and what it was made from are written by later
  requests or say only where words came from.
- Who may read a page is the policy service's answer and changes with no
  write of the task.

## Decision

1. **`tasks.made_in` holds the page**, written by the insert of the task
   and by no update. Only a caller who may write the page names it. A
   link and an origin write nothing there.
2. **`listPageTasks` asks for the page's read right and no right over
   tasks**, at every call. A delegated token needs `document.read` by
   name. A page that is not there and one the caller may not read are
   refused alike.
3. **A line is made of the head's title, assignee, helpers, status and
   due date**, with the task's ID and its outside mark. A task that does
   not open has no line.
4. **A task says `madeIn` only to a caller who reads the page** at that
   read. Where the page cannot be asked about, it is left out and the
   task is answered.
5. **The list is a read of rows with the outside mark**: a bot's run is
   answered it as it is answered tasks.
6. **The file of an organization's data names each task's page.**

## Alternatives rejected

- **Reading the line from the task's links.** Anyone who writes a task
  may link a page later, which would widen who sees a task given in a
  chat.
- **A copy of the line kept with the page.** It would keep the words
  readable after a share ends, and change only when written.

## Consequences

- `made_in` says in plaintext which page a task was made in.
- A task keeps its `made_in` when the page is deleted; nothing answers it.
- A page's list reads the policy service once for each call.

## Signs the decision was wrong

- A line is answered to somebody who cannot open the page.
- People link pages to tasks and expect the line to appear there.
