// The shared screens' task port over platform-sdk-ts (ADR-0377).
import type {
  AnswerDraft,
  NewTask,
  TaskMoveDraft,
} from "@garam/design/cowork/port/model.ts";
import {
  QuestionSettled,
  type TaskPort,
} from "@garam/design/cowork/port/port.ts";

import { questionModel, TASK_WAIT, taskModel } from "./cowork-task-model";
import type { TaskReply } from "./cowork-task-reply";
import * as reads from "./cowork-tasks-reads";
import * as writes from "./cowork-tasks-writes";
import * as kept from "./task-storage";

/** A refusal of a task call, or no answer to it: status 0. */
export class TaskError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string,
  ) {
    super(message);
    this.name = "TaskError";
  }
}

/**
 * What a task call answered, or a status 0 refusal once it has waited
 * too long: Server Actions queue, so one may not have started yet.
 */
export function answered<T>(work: Promise<TaskReply<T>>): Promise<T> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(
      () => reject(new TaskError("no answer in time", 0)),
      TASK_WAIT,
    );
    work.then(
      (reply) => {
        clearTimeout(timer);
        if (reply.ok) resolve(reply.value);
        else reject(new TaskError(reply.message, reply.status, reply.code));
      },
      (error: unknown) => {
        clearTimeout(timer);
        reject(new TaskError(String(error), 0));
      },
    );
  });
}

/**
 * Raised on the window as a task is made, answered or moved: what is
 * counted and listed of the tasks is then read again.
 */
export const TASK_CHANGED = "garam:task-changed";

// Raised whatever the call answered, since one that went unanswered may
// have been done.
export const telling = <T>(work: Promise<T>): Promise<T> =>
  work.finally(() => window.dispatchEvent(new Event(TASK_CHANGED)));

// A page nobody is assigned to is refused 400 `cowork.task`. It is
// handed on as not found, which the shared window stops drawing a task
// for, and keeps its code, which the shared lines tell it by.
const asTask = <T>(work: Promise<T>) =>
  work.catch((error: unknown) => {
    if (error instanceof TaskError && error.code === "cowork.task") {
      throw new TaskError(error.message, 404, error.code);
    }
    throw error;
  });

const tasked = async (work: ReturnType<typeof writes.createTask>) =>
  taskModel(await answered(work));

export function createTaskPort(org: string): Omit<TaskPort, "openTask"> {
  return {
    listPageTasks: async (page) =>
      (await answered(reads.listPageTasks(org, page))).tasks.map(taskModel),
    getTask: (page) => asTask(tasked(reads.getTask(org, page))),
    listQuestions: async (page) =>
      (await asTask(answered(reads.listQuestions(org, page)))).questions.map(
        questionModel,
      ),
    createTask: (made: NewTask) =>
      telling(
        tasked(
          writes.createTask(org, {
            title: made.title,
            forOwner: false,
            ...(made.body && { body: made.body }),
            ...(made.ask && { ask: made.ask }),
            ...(made.assignee && { assignee: made.assignee }),
            ...(made.due && { due: made.due }),
            ...(made.parent && { parent: made.parent }),
            ...(made.origin && { origin: made.origin }),
          }),
        ),
      ),
    moveTask: (page, draft: TaskMoveDraft) =>
      telling(
        tasked(
          writes.moveTask(org, page, {
            move: draft.move,
            over: draft.over,
            ...(draft.to && { to: draft.to }),
            ...(draft.note && { note: draft.note }),
            ...(draft.ask && { ask: draft.ask }),
          }),
        ),
      ),
    answerQuestion: (page, question, draft: AnswerDraft) =>
      telling(
        (async () => {
          const call = writes.answerQuestion(org, page, question, draft);
          try {
            return taskModel(await answered(call));
          } catch (error) {
            // Refused, so the call has answered: it may carry the
            // question as it stands.
            const refused = error instanceof TaskError && error.status !== 0;
            const settled = refused ? (await call).settled : undefined;
            if (settled) throw new QuestionSettled(questionModel(settled));
            throw error;
          }
        })(),
      ),
    withdrawQuestion: (page, question) =>
      telling(tasked(writes.withdrawQuestion(org, page, question))),
    readTaskDrafts: async (page) => kept.readDrafts(org, page),
    keepTaskDraft: async (draft) => kept.keepDraft(draft),
    dropTaskDraft: async (id) => kept.dropDraft(id),
    readReply: async (key) => kept.readKeptReply(key),
    keepReply: async (key, text) => kept.keepReplyText(key, text),
    dropReply: async (key) => kept.dropKeptReply(key),
  };
}
