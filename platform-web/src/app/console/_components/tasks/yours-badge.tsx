"use client";

import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";

import { answered, listMyTasks } from "@/features/orgs/actions";

import { applicationsReader, seatLetters } from "../seats/seat-letters";
import { keepMenusRead } from "./menus-read";
import { usePolled } from "./use-polled";

/** How often the menu's number is read again. */
export const YOURS_MS = 30_000;

// The tasks that are the person's turn, the seats asked of them and the
// applications for the seats they keep. A read of seats that fails
// leaves its number as it was; a server that keeps no seats never
// answers one.
function yoursReader() {
  const applications = applicationsReader();
  let asked = 0;
  let applied = 0;
  return async () => {
    const read = listMyTasks();
    keepMenusRead(read);
    const [tasks] = await Promise.all([
      answered(read),
      seatLetters().then(
        (list) => {
          asked = list.length;
        },
        () => {},
      ),
      applications().then(
        ({ list }) => {
          applied = list.length;
        },
        () => {},
      ),
    ]);
    return tasks.counts.yours + asked + applied;
  };
}

/**
 * How many tasks of every organization are the person's turn, with the
 * seats that wait for their answer, for the number beside the Inbox in
 * the menu. Undefined where there is none, or
 * where the server holds no tasks.
 */
export function useYoursCount(): number | undefined {
  const [read] = useState(yoursReader);
  const { data, failure, refresh } = usePolled(read, YOURS_MS);
  const path = usePathname();
  const shown = useRef(path);
  // Another screen may have been opened because of what changed it. The
  // first is read as the badge is drawn.
  useEffect(() => {
    if (shown.current === path) return;
    shown.current = path;
    refresh();
  }, [path, refresh]);
  // A server that holds no tasks has none to count.
  const gone =
    typeof failure === "object" &&
    failure !== null &&
    "status" in failure &&
    failure.status === 404;
  return data && !gone ? data : undefined;
}
