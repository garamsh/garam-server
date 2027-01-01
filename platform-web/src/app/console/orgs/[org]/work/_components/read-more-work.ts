"use server";

import { lookupFinishedTasks, lookupWorkWaiting } from "@/features/orgs";

import { workRead, type WorkRead } from "./work-rows";

/** The page after `next` of what waits, or of what `bot` finished. */
export async function readMoreWork(
  org: string,
  bot: string | null,
  next: string,
): Promise<WorkRead> {
  return workRead(
    org,
    await (bot === null
      ? lookupWorkWaiting(org, next)
      : lookupFinishedTasks(org, bot, next)),
  );
}
