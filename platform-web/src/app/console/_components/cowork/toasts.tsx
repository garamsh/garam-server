"use client";

import { useSyncExternalStore } from "react";

import { Button } from "@garam/design/ui/button";

/** One line said about what was done, with what takes it back. */
type Toast = {
  id: number;
  text: string;
  action?: { label: string; run: () => void };
};

/** How long a line stays. */
const STAYS = 8000;

// A store outside React, so a line said as a page goes away is still
// there on the page the person lands on.
let shown: readonly Toast[] = [];
let made = 0;
const listeners = new Set<() => void>();

function set(next: readonly Toast[]) {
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

export function notify(text: string, action?: Toast["action"]) {
  const id = ++made;
  set([...shown, { id, text, action }]);
  setTimeout(() => drop(id), STAYS);
}

export function Toasts() {
  const toasts = useSyncExternalStore(
    subscribe,
    () => shown,
    () => shown,
  );
  return (
    <ul
      aria-live="polite"
      className="fixed right-4 bottom-4 z-50 flex flex-col gap-2"
    >
      {toasts.map(({ id, text, action }) => (
        <li
          key={id}
          className="flex items-center gap-3 rounded-md border bg-popover px-3 py-2 text-sm text-popover-foreground shadow-md"
        >
          <span>{text}</span>
          {action && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                drop(id);
                action.run();
              }}
            >
              {action.label}
            </Button>
          )}
        </li>
      ))}
    </ul>
  );
}
