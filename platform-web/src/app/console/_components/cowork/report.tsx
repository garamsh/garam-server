"use client";

import { usePathname } from "next/navigation";
import { useEffect, useSyncExternalStore } from "react";

import type { CoworkPerson, CoworkTeam } from "@/features/orgs";
import type { WirePage } from "@/features/orgs/actions";

import { parseConsolePath } from "../navigation";

/** What the Cowork route reported for the list column (ADR-0288). */
export type ShellCowork = {
  org: string;
  /** Every page of the tree, without bodies. */
  tree: WirePage[];
  pins: WirePage[];
  /** Whether the server keeps drawers, as it said with the tree. */
  drawers?: boolean;
  /** The bots' memory page, where the caller may read it. */
  memory?: string;
  people: CoworkPerson[];
  teams: CoworkTeam[];
  timeZone: string;
  mayWrite: boolean;
};

// The store the organization's shell uses (org-shell.tsx): the list
// column renders above the routes and receives none of their data.
let reported: ShellCowork | null = null;
const listeners = new Set<() => void>();

function report(next: ShellCowork | null) {
  reported = next;
  for (const listener of listeners) listener();
}

/**
 * Takes a page the reader may no longer read off the list column, until
 * the route reports again.
 */
export function forgetShellPage(id: string) {
  if (reported === null) return;
  const others = (pages: WirePage[]) => pages.filter((page) => page.id !== id);
  report({
    ...reported,
    tree: others(reported.tree),
    pins: others(reported.pins),
  });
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
