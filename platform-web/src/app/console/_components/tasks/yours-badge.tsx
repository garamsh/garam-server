"use client";

import { usePathname } from "next/navigation";
import { useEffect } from "react";

import { answered, listMyTasks } from "@/features/orgs/actions";

import { usePolled } from "./use-polled";

/** How often the menu's number is read again. */
export const YOURS_MS = 30_000;

const read = async () => (await answered(listMyTasks())).counts.yours;

/**
 * How many tasks of every organization are the person's turn, for the
 * number beside the Inbox in the menu. Undefined where there is none, or
 * where the server holds no tasks.
 */
export function useYoursCount(): number | undefined {
  const { data, failure, refresh } = usePolled(read, YOURS_MS);
  const path = usePathname();
  // Another screen may have been opened because of what changed it.
  useEffect(() => refresh(), [path, refresh]);
  // A server that holds no tasks has none to count.
  const gone =
    typeof failure === "object" &&
    failure !== null &&
    "status" in failure &&
    failure.status === 404;
  return data && !gone ? data : undefined;
}
