"use client";

import { useSyncExternalStore } from "react";

import type { AnsweredLook } from "@garam/design/lib/bot-look";

// The looks read so far, by the bot's GRN. A GRN is one bot's in every
// organization, so one map serves them all.
let held: Readonly<Record<string, AnsweredLook>> = {};
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** Holds the looks a read answered. */
export function holdLooks(looks: Record<string, AnsweredLook>) {
  held = { ...held, ...looks };
  for (const listener of listeners) listener();
}

/**
 * The look chosen for a bot, where a read has answered one, so that a
 * face drawn from a GRN alone is the one the lists draw.
 */
export function useHeldLook(grn: string): AnsweredLook | undefined {
  return useSyncExternalStore(
    subscribe,
    () => held[grn],
    () => undefined,
  );
}
