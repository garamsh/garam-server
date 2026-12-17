"use client";

import { useCallback, useSyncExternalStore } from "react";

// `storage` fires in other tabs only; this one is dispatched here.
const CHANGE_EVENT = "garam-stored-item-change";

function subscribe(onChange: () => void): () => void {
  window.addEventListener(CHANGE_EVENT, onChange);
  window.addEventListener("storage", onChange);
  return () => {
    window.removeEventListener(CHANGE_EVENT, onChange);
    window.removeEventListener("storage", onChange);
  };
}

function read(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

/**
 * A string this browser keeps under `key`, and the way to change it;
 * null removes it. It is null on the server and where storage cannot be
 * read.
 */
export function useStoredItem(
  key: string,
): readonly [string | null, (value: string | null) => void] {
  const stored = useSyncExternalStore(
    subscribe,
    () => read(key),
    () => null,
  );
  const store = useCallback(
    (value: string | null) => {
      try {
        if (value === null) {
          window.localStorage.removeItem(key);
        } else {
          window.localStorage.setItem(key, value);
        }
      } catch {
        // A refused write leaves what was stored before.
      }
      window.dispatchEvent(new Event(CHANGE_EVENT));
    },
    [key],
  );
  return [stored, store];
}
