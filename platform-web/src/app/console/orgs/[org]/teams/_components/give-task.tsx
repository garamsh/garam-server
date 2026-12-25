"use client";

import { CoworkProvider } from "@garam/design/cowork/env/env.tsx";
import {
  GiveTask,
  type GiveTaskProps,
} from "@garam/design/teams/give-task.tsx";
import { useMemo } from "react";

import type { CoworkPerson } from "@/features/orgs";
import { createCoworkPort } from "@/features/orgs/actions";

import { useCoworkEnv } from "../../../../_components/cowork/env";
import { useWebTasks } from "../../../../_components/tasks/task-env";

const NONE: never[] = [];

/**
 * The window a task is written in from a team's page, inside the
 * organization's Cowork. `people` is whom it may be for.
 */
export function giveTaskFrom(org: string, people: CoworkPerson[]) {
  return function Give(props: GiveTaskProps) {
    const port = useMemo(() => createCoworkPort(org, { timeZone: "UTC" }), []);
    const me = people.find((person) => person.you)?.id ?? "";
    const tasks = useWebTasks(org, me, port);
    const env = useCoworkEnv(people, NONE, undefined, tasks);
    return (
      <CoworkProvider env={env}>
        <GiveTask {...props} />
      </CoworkProvider>
    );
  };
}
