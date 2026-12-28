"use client";

import { useLayoutEffect, useSyncExternalStore } from "react";

import { forgetHeld, HeldFor } from "@garam/design/hooks/use-held";

import { watchLoss } from "./remembered";

let account: string | undefined;
const listeners = new Set<() => void>();

const watch = (listener: () => void) => {
  listeners.add(listener);
  return () => void listeners.delete(listener);
};
const read = () => account;
const unread = () => undefined;

// Registered as the module loads: a refusal can be on the screen that
// first mounts the layout, before any effect of it has run.
watchLoss(forgetHeld);

/**
 * Keeps what the screens under it have read, so one opened again draws it
 * at once, for the account `HeldAccount` last named (ADR-0333's screens
 * hold it in memory alone). A loss of access drops it (ADR-0442).
 */
export function HeldConsole({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const held = useSyncExternalStore(watch, read, unread);
  return <HeldFor account={held}>{children}</HeldFor>;
}

/**
 * Says who is signed in, as the shell read it. Another account than the
 * one before leaves nothing of that one behind; a session that was not
 * read changes nothing.
 */
export function HeldAccount({ user }: { user: string | null }) {
  useLayoutEffect(() => {
    if (!user || user === account) return;
    if (account !== undefined) forgetHeld();
    account = user;
    for (const listener of listeners) listener();
  }, [user]);
  return null;
}
