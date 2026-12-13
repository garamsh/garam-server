"use client";

import { usePathname } from "next/navigation";
import { useEffect, useSyncExternalStore } from "react";

import { parseConsolePath } from "../navigation";
import type { TreeNode } from "./types";

/** What the Cowork route reported for the list column (ADR-0288). */
export type ShellCowork = {
  org: string;
  nodes: readonly TreeNode[];
  pins: readonly TreeNode[];
  mayWrite: boolean;
};

// The store the other routes' reports use (shell-folders.tsx): the list
// column renders above the routes and receives none of their data.
let reported: ShellCowork | null = null;
const listeners = new Set<() => void>();

function report(next: ShellCowork | null) {
  reported = next;
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Reports the organization's Cowork tree while mounted; renders nothing. */
export function ReportShellCowork(props: ShellCowork) {
  const key = JSON.stringify(props);
  useEffect(() => {
    report(JSON.parse(key) as ShellCowork);
    return () => report(null);
  }, [key]);
  return null;
}

/** The tree reported for the organization the pathname is inside. */
export function useShellCowork(): ShellCowork | undefined {
  const location = parseConsolePath(usePathname());
  const current = useSyncExternalStore(
    subscribe,
    () => reported,
    () => null,
  );
  if (location.kind !== "org" || current?.org !== location.org) {
    return undefined;
  }
  return current;
}
