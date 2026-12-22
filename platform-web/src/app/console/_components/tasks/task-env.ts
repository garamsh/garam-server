"use client";

import type { CoworkEnv } from "@garam/design/cowork/env/env.tsx";
import type { CoworkPort, TaskPort } from "@garam/design/cowork/port/port.ts";
import type { TaskWord } from "@garam/design/cowork/task/words.ts";
import { useRouter } from "next/navigation";
import { useMemo } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "../cowork/links";

/**
 * What the shared screens need to draw tasks (ADR-0377), for an
 * organization and the signed-in person; nothing where the server holds
 * no tasks or nobody is known to be signed in. The port it hands on
 * keeps its identity: a task's window reads again where it changes.
 */
export function useWebTasks(
  org: string,
  person: string,
  port:
    | (Omit<TaskPort, "openTask"> & Pick<CoworkPort, "getPage" | "listPages">)
    | undefined,
): Pick<CoworkEnv, "signedIn" | "tasks"> | undefined {
  const translate = useTranslator();
  const router = useRouter();
  const tasks = useMemo(
    () =>
      port && {
        port: {
          ...port,
          // A task has its page's address and no other.
          openTask: (page: string) => router.push(coworkHref(org, page)),
        },
        t: (word: TaskWord, vars?: Record<string, string | number>) =>
          translate(`cowork.task.${word}`, vars),
      },
    [port, org, router, translate],
  );
  return useMemo(
    () => (tasks && person ? { signedIn: { person, org }, tasks } : undefined),
    [tasks, person, org],
  );
}
