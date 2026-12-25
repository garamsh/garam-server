"use client";

import { useSyncExternalStore } from "react";

import { Toast } from "@garam/design/ui/toast";

/** One line said about what was done, with what takes it back. */
type Line = {
  id: number;
  text: string;
  action?: { label: string; run: () => void };
};

/** How long a line stays. */
const STAYS = 8000;

// A store outside React, so a line said as a page goes away is still
// there on the page the person lands on.
let shown: readonly Line[] = [];
let made = 0;
const listeners = new Set<() => void>();

function set(next: readonly Line[]) {
  shown = next;
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

const drop = (id: number) => set(shown.filter((toast) => toast.id !== id));

export function notify(text: string, action?: Line["action"]) {
  set([...shown, { id: ++made, text, action }]);
}

export function Toasts() {
  const lines = useSyncExternalStore(
    subscribe,
    () => shown,
    () => shown,
  );
  return lines.map(({ id, text, action }) => (
    <Toast
      key={id}
      title={text}
      action={
        action && {
          label: action.label,
          run: () => {
            drop(id);
            action.run();
          },
        }
      }
      duration={STAYS}
      close={() => drop(id)}
    />
  ));
}
