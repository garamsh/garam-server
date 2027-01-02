"use server";

// Next.js exports no public test for its redirect throw; this is the
// module `redirect()` itself builds the error from.
import { isRedirectError } from "next/dist/client/components/redirect-error";
import { z } from "zod";

import { garamFetchAuthenticated, garamFetchEveryPage } from "@/lib/garam";

import { orgPath } from "./orgs";

/** A task as a choice offers it; one without a title is not the reader's. */
export type ReadableTask = { id: string; title?: string };

const TaskPage = z.object({
  tasks: z.array(z.object({ id: z.string(), title: z.string() })),
  nextPageToken: z.string().optional(),
});

// The tasks of a person's own, and those they were added to read.
const LISTS: Record<string, string>[] = [
  {},
  { done: "true" },
  { as: "reader" },
  { as: "reader", done: "true" },
];

/**
 * Every task of the organization the signed-in person may read, whether
 * it is done or not, by its title. Null where garam did not answer.
 */
export async function readMyTasks(org: string): Promise<ReadableTask[] | null> {
  try {
    const lists = await Promise.all(
      LISTS.map((list) =>
        garamFetchEveryPage(
          `/me/tasks?${new URLSearchParams({ org, ...list })}`,
          TaskPage,
          (page) => page.tasks,
        ),
      ),
    );
    const found = new Map(lists.flat().map(({ id, title }) => [id, title]));
    return [...found].map(([id, title]) => ({ id, title }));
  } catch (error) {
    if (isRedirectError(error)) throw error;
    return null;
  }
}

/**
 * The task of `id`, without a title where the signed-in person may not
 * read it: garam says of such a task neither that it is there nor not.
 * Null where garam did not answer.
 */
export async function readTaskOfLink(
  org: string,
  id: string,
): Promise<ReadableTask | null> {
  try {
    const { tasks } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/tasks?${new URLSearchParams({ id })}`,
      TaskPage,
    );
    return { id, title: tasks.find((task) => task.id === id)?.title };
  } catch (error) {
    if (isRedirectError(error)) throw error;
    return null;
  }
}
