"use client";

import { usePathname, useSearchParams } from "next/navigation";
import { useEffect, useSyncExternalStore } from "react";

import { forgetStatuses } from "./use-statuses";

import { CHOSEN_ORG_COOKIE } from "@/lib/chosen-org";

import { parseConsolePath, type ConsoleLocation } from "./navigation";
import type { OrgRole } from "./org-role";

/** One chat of the caller as the list column and the dock draw it (ADR-0276). */
export type ShellChat = {
  /** The identifier and name of the organization the chat is in. */
  org: string;
  orgName: string;
  /** Up to three of the other one's teams there, and how many more. */
  teams: readonly string[];
  moreTeams: number;
  /** The GRN of the other participant, or of the group. */
  with: string;
  group: boolean;
  /**
   * The name the organization has for it, else the GRN's last segment;
   * empty for a bot that is gone and left no name.
   */
  name: string;
  /** The caller's own name for the chat. */
  named?: string;
  archived?: boolean;
  /** The other one is a bot that is gone. */
  gone?: boolean;
  unread: number;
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
  /** What the times are read against: the moment and zone of the read. */
  read: { now: string; timeZone: string };
  /**
   * The organizations whose chats this page is without, each with the
   * token it was asked with, which reads them again.
   */
  missed: readonly { org: string; name: string; token: string | null }[];
  /** Every organization the list is of, empty where it was not said. */
  orgs: readonly { org: string; name: string }[];
  /** Those whose chat the caller may not read, left out of `orgs`. */
  denied: readonly string[];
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
};

// The organization's layout reads these; the list column and the palette
// render above that layout and never receive its params. A store
// rather than a context carries them up: a context provider above the
// page re-renders on the report, and a page boundary still streaming
// in then switches to client rendering and leaves the streamed copy in
// the document. It keeps each organization's last report and which was
// last on this tab's screen, so a screen of no organization still shows
// the menu of the one the tab was in.
let reports: ReadonlyMap<string, OrgShell> = new Map();
let onTab: string | null = null;
// The chats are of every organization, so the last that were read stand
// while another organization's report is on its way.
let lastChats: ShellChats | undefined;
const listeners = new Set<() => void>();

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** The year the last opened organization is remembered for. */
const CHOSEN_SECONDS = 365 * 24 * 60 * 60;

/** Remembers the organization as the one last opened (ADR-0399). */
export function rememberChosen(org: string) {
  document.cookie = `${CHOSEN_ORG_COOKIE}=${org}; Path=/console; Max-Age=${CHOSEN_SECONDS}; SameSite=Lax`;
}

/**
 * Reports what the shell needs from `org` while mounted; renders
 * nothing. It writes from an effect, so the store is only ever written
 * in a browser and no request on the server sees another's answers.
 * Where a read was `missed`, a part that came back empty stays as it was
 * last reported, so an outage does not empty the menu. A report of the
 * cookie's choice (`chosen`) names the tab's organization only while the
 * tab has none, so another tab's choice does not move this one.
 */
export function ReportOrgShell({
  missed = false,
  chosen = false,
  ...shell
}: OrgShell & { missed?: boolean; chosen?: boolean }) {
  useEffect(() => {
    const last = missed ? reports.get(shell.org) : undefined;
    const next = last
      ? {
          org: shell.org,
          name: shell.name ?? last.name,
          user: shell.user ?? last.user,
          role: shell.role ?? last.role,
          hidden: shell.hidden.length > 0 ? shell.hidden : last.hidden,
          chats: shell.chats ?? last.chats,
        }
      : shell;
    reports = new Map(reports).set(next.org, next);
    lastChats = newer(next.chats, lastChats);
    // A name is read from the caller's own list: no name, no claim that
    // the organization is theirs.
    if (next.name !== null && (!chosen || onTab === null)) {
      // Written as the tab arrives at it, not on each read of the page,
      // which a tab left open does by itself.
      if (!chosen && onTab !== next.org) rememberChosen(next.org);
      onTab = next.org;
    }
    for (const listener of listeners) listener();
    // The props arrive as one serialized object per render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    missed,
    chosen,
    shell.org,
    shell.name,
    shell.user?.grn,
    shell.user?.nickname,
    shell.role,
    shell.hidden,
    shell.chats,
  ]);
  return null;
}

/** Forgets every report, between one test and the next. */
export function forgetOrgShells() {
  reports = new Map();
  onTab = null;
  lastChats = undefined;
  forgetStatuses();
}

/**
 * The chats to list beside `org`: what it reported, else the last read
 * of any organization. Null where they could not be read, and undefined
 * while no report is in.
 */
export function useMyChats(org: string | null): ShellChats | null | undefined {
  const report = useOrgShell(org);
  const last = useSyncExternalStore(
    subscribe,
    () => lastChats,
    () => undefined,
  );
  // A report kept from an earlier visit is behind what was read since.
  return newer(report?.chats, last) ?? (report ? null : undefined);
}

/** The later read of the two, of those there are. */
function newer(
  one: ShellChats | null | undefined,
  other: ShellChats | undefined,
): ShellChats | undefined {
  if (!one) return other;
  return other && other.read.now > one.read.now ? other : one;
}

/**
 * Where the pathname and its query are, read in the browser and on the
 * server alike.
 */
export function useConsoleLocation(): ConsoleLocation {
  return parseConsolePath(usePathname(), useSearchParams());
}

/**
 * The organization whose menu is shown: the one in the address, else
 * the one this tab last showed, else the one chosen when the console
 * was opened. Null where the caller belongs to none.
 */
export function useMenuOrg(chosen: string | null): string | null {
  const location = useConsoleLocation();
  const tab = useSyncExternalStore(
    subscribe,
    () => onTab,
    () => null,
  );
  return location.kind === "org" ? location.org : (tab ?? chosen);
}

/**
 * What `org` last reported, once its layout has. A report for another
 * organization is not this one's.
 */
export function useOrgShell(org: string | null): OrgShell | undefined {
  return useSyncExternalStore(
    subscribe,
    () => (org === null ? undefined : reports.get(org)),
    () => undefined,
  );
}
