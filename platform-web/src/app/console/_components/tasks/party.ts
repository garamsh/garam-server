import type { Party, Task } from "@garam/design/cowork/port/model.ts";

/**
 * Whom a task is between the person and: whoever does what they gave,
 * and whoever gave what they got. It is the person only for a task
 * they gave themselves.
 */
export const otherOf = (task: Task, person: string): Party =>
  task.requestedBy.id === person ? task.assignee : task.requestedBy;

/**
 * Whose name a task stands under. Where the person's turn came of a
 * question or a hand-back it is whoever made that move. Where it waits
 * in their review after another move, which may be their own, it is
 * the assignee's. Otherwise it is the other party's, and the one waited
 * for where the person gave the task to themselves.
 */
export function partyOf(task: Task, person: string): Party {
  const { stage, status, last, assignee, next } = task;
  if (stage === "yours") {
    const moved = last.move === "ask" || last.move === "return";
    if (moved && last.by.id !== person) return last.by;
    if (status === "review") return assignee;
  }
  const other = otherOf(task, person);
  if (stage === "waiting" && other.id === person && next) return next;
  return other;
}
