"use server";

// The reads of tasks and notices (ADR-0377). Those a screen asks again
// and again are asked over GET (`cowork-read-table.ts`) and answer a
// refusal rather than throw it, so what is already drawn can stay.
import { seen } from "./tasks-served";
import { isRedirectError } from "next/dist/client/components/redirect-error";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { QuestionShape, TASK_WAIT, TaskShape } from "./cowork-task-model";
import { pagePath, reply, send, type TaskReply } from "./cowork-task-reply";
import { everyOrgPath, type ListHow, ListHowShape, OrgId } from "./every-org";

type Schemas = components["schemas"];

const TaskParser = parserFor<Schemas["CoworkTask"]>()(TaskShape);
const PageTasksParser = parserFor<Schemas["CoworkPageTasks"]>()(
  z.object({ tasks: z.array(TaskShape) }),
);
const QuestionsParser = parserFor<Schemas["CoworkQuestionList"]>()(
  z.object({ questions: z.array(QuestionShape) }),
);
const Count = z.number();
const TaskListParser = parserFor<Schemas["CoworkTaskList"] & ListHow>()(
  z.object({
    tasks: z.array(TaskShape),
    counts: z.object({
      yours: Count,
      delivered: Count,
      doing: Count,
      waiting: Count,
      done: Count,
    }),
    nextPageToken: z.string().optional(),
    ...ListHowShape,
  }),
);
const NoticeListParser = parserFor<Schemas["CoworkNoticeList"] & ListHow>()(
  z.object({
    notices: z.array(
      z.object({
        id: z.string(),
        org: z.string().optional(),
        orgName: z.string().optional(),
        page: z.string().optional(),
        share: z.string().optional(),
        comment: z.string().optional(),
        thread: z.string().optional(),
        title: z.string(),
        kind: z.custom<Schemas["CoworkNotice"]["kind"]>(),
        by: z.object({ id: z.string(), name: z.string(), bot: z.boolean() }),
        at: z.string(),
        read: z.boolean(),
      }),
    ),
    unread: Count,
    nextPageToken: z.string().optional(),
    ...ListHowShape,
  }),
);

export type TaskList = z.infer<typeof TaskListParser>;
export type NoticeList = z.infer<typeof NoticeListParser>;

const read = () => ({ signal: AbortSignal.timeout(TASK_WAIT) });
const paged = (path: string, token?: string, org?: string) =>
  everyOrgPath(
    path,
    token === undefined ? undefined : z.string().max(4096).parse(token),
    org === undefined ? undefined : OrgId.parse(org),
  );

export async function getTask(
  org: string,
  page: string,
): Promise<TaskReply<z.infer<typeof TaskParser>>> {
  return reply(() =>
    garamFetchAuthenticated(`${pagePath(org, page)}/task`, TaskParser, read()),
  );
}

export async function listPageTasks(org: string, page: string) {
  return reply(() =>
    garamFetchAuthenticated(
      `${pagePath(org, page)}/tasks`,
      PageTasksParser,
      read(),
    ),
  );
}

export async function listQuestions(org: string, page: string) {
  return reply(() =>
    garamFetchAuthenticated(
      `${pagePath(org, page)}/questions`,
      QuestionsParser,
      read(),
    ),
  );
}

export async function listMyTasks(token?: string, org?: string) {
  return reply(() =>
    garamFetchAuthenticated(
      paged("/me/cowork/tasks", token, org),
      TaskListParser,
      read(),
    ),
  );
}

export async function listMyDoneTasks(token?: string, org?: string) {
  return reply(() =>
    garamFetchAuthenticated(
      paged("/me/cowork/tasks/done", token, org),
      TaskListParser,
      read(),
    ),
  );
}

export async function listMyNotices(token?: string, org?: string) {
  return reply(() =>
    garamFetchAuthenticated(
      paged("/me/cowork/notices", token, org),
      NoticeListParser,
      read(),
    ),
  );
}

export async function markNoticesRead(ids: string[]) {
  return reply(() =>
    garamFetchAuthenticated("/me/cowork/notices/read", z.unknown(), {
      ...send("POST", { ids: z.array(z.string()).min(1).max(100).parse(ids) }),
      ...read(),
    }),
  );
}

/**
 * Whether this server holds tasks. Only its saying there is no such
 * route counts against it: any other failure is of the moment, and the
 * screens with tasks say it where they read.
 */
export async function tasksServed(): Promise<boolean> {
  // No screen waits for this read again.
  if (seen.tasks) return true;
  try {
    await garamFetchAuthenticated("/me/cowork/tasks?pageSize=1", z.unknown(), {
      signal: AbortSignal.timeout(TASK_WAIT),
    });
    seen.tasks = true;
    return true;
  } catch (error) {
    if (error instanceof GaramApiError) return error.status !== 404;
    if (isRedirectError(error)) throw error;
    return true;
  }
}
