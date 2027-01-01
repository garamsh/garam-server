import { z } from "zod";

import {
  GaramApiError,
  garamFetchAuthenticated,
  garamFetchEveryPage,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { GrnParser, orgPath, refusableRead, type RefusableRead } from "./orgs";

/** One of the organization's bots and how much it finished (garam ADR-0490). */
export type WorkBot = components["schemas"]["WorkBot"];

type Person = components["schemas"]["TaskPerson"];
type Task = components["schemas"]["Task"];
type WireTasks = components["schemas"]["WorkTaskList"];

/**
 * A task of one of the organization's bots, as the server lets this reader
 * know it: `task` is absent for who is not in it, and nothing says why.
 */
export type WorkTask = {
  bot: Person;
  at: string;
  said?: string;
  task?: Pick<Task, "id" | "title" | "unreadable">;
};
export type WorkTaskPage = { tasks: WorkTask[]; nextPageToken?: string };

const PersonParser = parserFor<Person>()(
  z.object({
    id: GrnParser,
    name: z.string(),
    bot: z.boolean(),
    look: z.custom<components["schemas"]["BotLook"]>().optional(),
  }),
);

const WorkBotsParser = parserFor<components["schemas"]["WorkBotList"]>()(
  z.object({
    bots: z.array(
      z.object({
        bot: PersonParser,
        provisioningState: z
          .enum(["pending", "provisioned", "ready", "failed"])
          .optional(),
        runtimeState: z
          .enum(["unknown", "connected", "disconnected"])
          .optional(),
        availability: z
          .object({
            status: z.enum(["True", "False", "Unknown"]),
            reason: z.string(),
          })
          .optional(),
        finished: z.number(),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);

// A screen draws the title and what was said alone, so no more of a task is
// asked to be there.
const WorkTasksParser: z.ZodType<WorkTaskPage> = z.object({
  tasks: z.array(
    z.object({
      bot: PersonParser,
      at: z.string(),
      said: z.string().optional(),
      task: z
        .object({
          id: z.string(),
          title: z.string(),
          unreadable: z.boolean().optional(),
        })
        .optional(),
    }),
  ),
  nextPageToken: z.string().optional(),
}) satisfies z.ZodType<Pick<WireTasks, "nextPageToken"> & WorkTaskPage>;

/**
 * A read of the bots' work. `missing` is a 404: an organization whose tasks
 * are not moved yet, or a bot the list of bots does not answer the reader.
 */
export type WorkAnswer<T> = RefusableRead<T> | { status: "missing" };

async function workRead<T>(read: Promise<T>): Promise<WorkAnswer<T>> {
  try {
    return { status: "ok", data: await read };
  } catch (error) {
    if (error instanceof GaramApiError && error.status === 404) {
      return { status: "missing" };
    }
    return refusableRead(Promise.reject(error));
  }
}

const page = (path: string, after?: string) =>
  workRead(
    garamFetchAuthenticated(
      after === undefined
        ? path
        : `${path}?pageToken=${encodeURIComponent(after)}`,
      WorkTasksParser,
    ),
  );

/** Every bot of the organization's own, with its state and its count. */
export function lookupWorkBots(org: string): Promise<WorkAnswer<WorkBot[]>> {
  return workRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/work/bots`,
      WorkBotsParser,
      (list) => list.bots,
    ),
  );
}

/** The tasks of the organization's bots that wait for a person, latest first. */
export function lookupWorkWaiting(
  org: string,
  after?: string,
): Promise<WorkAnswer<WorkTaskPage>> {
  return page(`/orgs/${orgPath(org)}/work/waiting`, after);
}

/** What one bot finished in the last 30 days, latest first. */
export function lookupFinishedTasks(
  org: string,
  bot: string,
  after?: string,
): Promise<WorkAnswer<WorkTaskPage>> {
  return page(
    `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}/finished-tasks`,
    after,
  );
}
