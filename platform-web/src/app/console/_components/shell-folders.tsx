"use client";

import { usePathname } from "next/navigation";
import { useEffect, useSyncExternalStore } from "react";

import { parseConsolePath } from "./navigation";

/** A folder of an organization's documents, as the list column draws it. */
export type ShellFolder = { id: string; name: string; documents: number };

/** What the Documents route reported for the list column. */
export type ShellFolders = {
  org: string;
  folders: readonly ShellFolder[];
  /** How many documents are in no folder. */
  top: number;
};

// The same store as the organization's shell (org-shell.tsx): the list
// column renders above the routes and receives none of their data, so a
// route reports what the column draws from an effect, and no request on
// the server sees another's answers.
let reported: ShellFolders | null = null;
const listeners = new Set<() => void>();

function report(next: ShellFolders | null) {
  reported = next;
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/**
 * Reports the organization's document folders while mounted; renders
 * nothing. The Documents layout mounts it, so the folders stay in the
 * column on a document's page too.
 */
export function ReportShellFolders({ org, folders, top }: ShellFolders) {
  const key = JSON.stringify([org, folders, top]);
  useEffect(() => {
    report({ org, folders, top });
    return () => report(null);
    // The props arrive as one serialized object per render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  return null;
}

/** The folders reported for the organization the pathname is inside. */
export function useShellFolders(): ShellFolders | undefined {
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
