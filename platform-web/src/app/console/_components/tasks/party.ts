import type { Party, Task } from "@garam/design/cowork/port/model.ts";

/**
 * Whom a task is between the person and: whoever does what they gave,
 * and whoever gave what they got. It is the person only for a task
 * they gave themselves.
 */
export const otherOf = (task: Task, person: string): Party =>
  task.requestedBy.id === person ? task.assignee : task.requestedBy;

/**
 * Whose name a task stands under: the asker's where the person's turn
 * is a question, and the other party's otherwise.
 */
export function partyOf(task: Task, person: string): Party {
  const { stage, last } = task;
  const asks =
    stage === "yours" && last.move === "ask" && last.by.id !== person;
  return asks ? last.by : otherOf(task, person);
}
