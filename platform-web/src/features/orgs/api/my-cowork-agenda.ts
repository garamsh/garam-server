"use server";

import { z } from "zod";

import { lookupMyCoworkSchedule, lookupMyCoworkTodos } from "./cowork";

/** A schedule or a to-do of the caller's, as the palette lists it. */
export interface MineEntry {
  id: string;
  title: string;
  /** When a meeting starts, or a to-do is due; absent where unsaid. */
  at?: string;
}

const When = z.object({ start: z.string(), end: z.string().optional() });

const SPAN_MS = 90 * 24 * 60 * 60 * 1000;

/**
 * The meetings not over yet and the to-dos not done, for the command
 * palette (ADR-0416). A list the server does not answer is left out.
 */
export async function listMyCoworkAgenda(
  org: string,
): Promise<{ schedule: MineEntry[]; todos: MineEntry[] }> {
  const slug = z.string().min(1).parse(org);
  const now = Date.now();
  const [schedule, todos] = await Promise.all([
    lookupMyCoworkSchedule(slug, new Date(now), new Date(now + SPAN_MS)),
    lookupMyCoworkTodos(slug),
  ]);
  return {
    schedule:
      schedule.status === "ok"
        ? schedule.data.entries.flatMap(({ page }) => {
            const when = When.safeParse(page.properties.when);
            if (!when.success) return [];
            if (Date.parse(when.data.end ?? when.data.start) < now) return [];
            return [{ id: page.id, title: page.title, at: when.data.start }];
          })
        : [],
    todos:
      todos.status === "ok"
        ? todos.data.entries.map(({ page }) => {
            const due = When.safeParse(page.properties.due);
            return {
              id: page.id,
              title: page.title,
              at: due.success ? due.data.start : undefined,
            };
          })
        : [],
  };
}
