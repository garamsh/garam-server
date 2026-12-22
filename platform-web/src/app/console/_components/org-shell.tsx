"use client";

import { usePathname } from "next/navigation";
import { useEffect, useRef, useSyncExternalStore } from "react";

import { parseConsolePath } from "./navigation";
import type { OrgRole } from "./org-role";

/** One chat of the caller as the list column and the dock draw it (ADR-0276). */
export type ShellChat = {
  /** The GRN of the other participant, or of the group. */
  with: string;
  group: boolean;
  /** The name the organization's lists gave it, else the GRN's last segment. */
  name: string;
  unread: number;
  /** The words of the last message, where there is one. */
  last: string | null;
  /** When the last message was said. */
  at: string | null;
};

/**
 * The first page of the caller's conversations, the latest first, and
 * how many messages are unread over all of them. `next` is the cursor
 * of the page after it.
 */
export type ShellChats = {
  rows: readonly ShellChat[];
  next: string | null;
  unread: number;
  /**
   * Whether the organization has a bot to start a chat with; false
   * leaves New chat out of the column. Left out where it was not read.
   */
  bots?: boolean;
};

/**
 * What the organization's layout read for the shell around its pages:
 * its name, who the caller is, their role and the sections the
 * server denies them, and their chats. A part whose read failed is
 * empty: no name, no user, no role, no entry left out, no chats.
 */
export type OrgShell = {
  org: string;
  name: string | null;
  user: { grn: string; nickname: string } | null;
  role: OrgRole | null;
  /** Keys of the sections whose read the server denied. */
  hidden: readonly string[];
  /** Null where the chats were not read or the server denied them. */
  chats?: ShellChats | null;
  /** How many people the organization has; left out where not read. */
  people?: number;
  /** What the menu's buttons offer: only what the server allows. */
  may?: { createBot: boolean; invite: boolean };
};

// The organization's layout reads these; the list column and the palette
// render above that layout and never receive its params. A store
// rather than a context carries them up: a context provider above the
// page re-renders on the report, and a page boundary still streaming
// in then switches to client rendering and leaves the streamed copy in
// the document.
let reported: OrgShell | null = null;
const listeners = new Set<() => void>();

function report(next: OrgShell | null) {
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
 * Reports what the shell needs from `org` while mounted; renders
 * nothing. It writes from an effect, so the store is only ever written
 * in a browser and no request on the server sees another's answers.
 * Where a read was `missed`, a part that came back empty stays as it was
 * last reported, so an outage does not empty the menu.
 */
export function ReportOrgShell({
  missed = false,
  ...shell
}: OrgShell & { missed?: boolean }) {
  const kept = useRef<OrgShell | null>(null);
  useEffect(() => {
    const last = kept.current;
    const next =
      missed && last?.org === shell.org
        ? {
            org: shell.org,
            name: shell.name ?? last.name,
            user: shell.user ?? last.user,
            role: shell.role ?? last.role,
            hidden: shell.hidden.length > 0 ? shell.hidden : last.hidden,
            chats: shell.chats ?? last.chats,
            people: shell.people ?? last.people,
            may: shell.may ?? last.may,
          }
        : shell;
    kept.current = next;
    report(next);
    return () => report(null);
    // The props arrive as one serialized object per render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    missed,
    shell.org,
    shell.name,
    shell.user?.grn,
    shell.user?.nickname,
    shell.role,
    shell.hidden,
    shell.chats,
    shell.people,
    shell.may,
  ]);
  return null;
}

/**
 * What the organization the pathname is inside reported, once its
 * layout has. A report for another organization is not this one's, so
 * it is ignored.
 */
export function useOrgShell(): OrgShell | undefined {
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
