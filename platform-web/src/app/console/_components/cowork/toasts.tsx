"use client";

import { useEffect, useRef, useSyncExternalStore } from "react";

import { Toast } from "@garam/design/ui/toast";
import { CircleAlertIcon } from "lucide-react";
import { usePathname } from "next/navigation";

import { UNDO_MS } from "../undo-toast";

type Action = {
  label: string;
  run: () => unknown;
  /**
   * Says the action takes an act back, and what is said where that is
   * refused. Such an offer lasts `UNDO_MS` of the clock: a late reverse
   * would write over what was changed since.
   */
  undoFailed?: string;
};

/** One line said about what was done, with what takes it back. */
type Line = {
  id: number;
  text: string;
  action?: Action;
  /** The organization whose names it says, shown in that one alone. */
  org?: string;
  /** A failure, with the reason where the text does not give it. */
  failed?: boolean;
  reason?: string;
};

/** How long a line that offers no reverse stays. */
const STAYS = 8000;

// A store outside React, so a line said as a page goes away is still
// there on the page the person lands on.
let shown: readonly Line[] = [];
let made = 0;
const listeners = new Set<() => void>();
const lapses = new Map<number, ReturnType<typeof setTimeout>>();

function set(next: readonly Line[]) {
  shown = next;
  for (const [id, lapse] of lapses) {
    if (!next.some((line) => line.id === id && line.action)) {
      clearTimeout(lapse);
      lapses.delete(id);
    }
  }
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

const drop = (id: number) => set(shown.filter((line) => line.id !== id));

const patch = (id: number, change: Partial<Line>) =>
  set(shown.map((line) => (line.id === id ? { ...line, ...change } : line)));

export function notify(text: string, action?: Action, org?: string) {
  const id = ++made;
  set([...shown, { id, text, action, org }]);
  if (action?.undoFailed !== undefined) {
    lapses.set(
      id,
      setTimeout(() => drop(id), UNDO_MS),
    );
  }
}

/** Says what did not work, until the person closes it. */
export function notifyFailure(text: string) {
  set([...shown, { id: ++made, text, failed: true }]);
}

// A refused reverse is said on the line that offered it.
async function take(line: Line, action: Action) {
  const { undoFailed } = action;
  if (undoFailed === undefined) {
    drop(line.id);
    action.run();
    return;
  }
  patch(line.id, { action: undefined });
  try {
    await action.run();
    drop(line.id);
  } catch (error) {
    patch(line.id, {
      text: undoFailed,
      reason: error instanceof Error ? error.message : String(error),
      failed: true,
    });
  }
}

export function Toasts() {
  const lines = useSyncExternalStore(
    subscribe,
    () => shown,
    () => shown,
  );
  const org = usePathname()?.match(/^\/console\/orgs\/([^/]+)/)?.[1];
  // The lines of one organization are not carried into another, nor out
  // of the console.
  const last = useRef(org);
  useEffect(() => {
    if (org === undefined) return;
    if (last.current !== undefined && last.current !== org) set([]);
    last.current = org;
  }, [org]);
  useEffect(() => () => set([]), []);
  return lines
    .filter((line) => !line.org || !org || line.org === org)
    .map((line) => {
      const { id, text, action, failed, reason } = line;
      return (
        <Toast
          // What became a failure is a new notice, and interrupts.
          key={`${id} ${failed ? "failed" : "said"}`}
          alert={failed}
          icon={failed ? <CircleAlertIcon aria-hidden /> : undefined}
          first={action?.undoFailed !== undefined}
          title={text}
          action={
            action && {
              label: action.label,
              run: () => void take(line, action),
            }
          }
          duration={
            failed || action?.undoFailed !== undefined ? undefined : STAYS
          }
          close={() => drop(id)}
        >
          {reason ? (
            <span className="mt-px block text-xs break-words text-muted-foreground">
              {reason}
            </span>
          ) : null}
        </Toast>
      );
    });
}
