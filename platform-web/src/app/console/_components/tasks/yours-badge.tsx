"use client";

import { usePathname } from "next/navigation";
import { useEffect } from "react";

import { answered, listMyTasks } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { usePolled } from "./use-polled";

/** How often the menu's number is read again. */
export const YOURS_MS = 30_000;

const read = async () => (await answered(listMyTasks())).counts.yours;

/**
 * How many tasks of every organization are the person's turn, beside
 * the Inbox in the menu. Nothing where there is none, or where the
 * server holds no tasks.
 */
export function YoursBadge() {
  const t = useTranslator();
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
  if (!data || gone) return null;
  return (
    <span className="inline-flex min-w-5 items-center justify-center rounded-full bg-primary px-1.5 text-xs font-medium text-primary-foreground tabular-nums">
      <span aria-hidden>{data}</span>
      <span className="sr-only">{t("tasks.yoursCount", { count: data })}</span>
    </span>
  );
}
