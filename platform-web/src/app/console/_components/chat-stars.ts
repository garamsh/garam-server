"use client";

import { useSyncExternalStore } from "react";

// The chats a person starred, kept in this browser under their account,
// as the desktop keeps its own on its PC. A chat is named by the GRN of
// its other end, and no name is kept with it.
const PREFIX = "garam-chat-stars:";

const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  // Another tab of the same browser stars too.
  window.addEventListener("storage", listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener("storage", listener);
  };
}

function kept(me: string): string {
  try {
    return localStorage.getItem(PREFIX + me) ?? "[]";
  } catch {
    return "[]";
  }
}

function parse(stored: string): string[] {
  try {
    const value: unknown = JSON.parse(stored);
    return Array.isArray(value)
      ? value.filter((one) => typeof one === "string")
      : [];
  } catch {
    return [];
  }
}

/**
 * The starred chats of `me`, the first starred first, and how one is
 * starred or not. All that draws them changes together. A browser that
 * keeps nothing for this site stars nothing.
 */
export function useChatStars(me: string) {
  const all = parse(
    useSyncExternalStore(
      subscribe,
      () => kept(me),
      () => "[]",
    ),
  );
  return {
    all,
    toggle: (grn: string) => {
      const old = parse(kept(me));
      const next = old.includes(grn)
        ? old.filter((one) => one !== grn)
        : [...old, grn];
      try {
        localStorage.setItem(PREFIX + me, JSON.stringify(next));
      } catch {
        return;
      }
      for (const listener of listeners) listener();
    },
  };
}
