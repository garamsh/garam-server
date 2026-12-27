"use client";

import {
  dropAll,
  holdsAny,
  discard,
  holdsUnkept,
  keepAll,
  lose,
  stranded,
  type Stranded,
} from "@garam/design/cowork/page/use-page.ts";
import type { FilePort } from "@garam/design/cowork/files/port.ts";
import { useRouter } from "next/navigation";
import { useEffect, useMemo } from "react";

import {
  createCoworkPort,
  createDraftStore,
  createFilePort,
  sweepDrafts,
  watchAccount,
  type WebCoworkPort,
} from "@/features/orgs/actions";
import { watchDrafts } from "@/lib/kept-drafts";
import { keepsWriting } from "@/lib/stale-tab";
import { browserTimeZone, DEFAULT_TIME_ZONE } from "@/lib/time-zone";

import { useConsoleLocation } from "../org-shell";
import { forgetScreens, watchLoss } from "../remembered";

/**
 * One port for each person and organization for as long as the tab
 * runs. The shared screens leave an edit the server would not keep with
 * the port it was written on, so a port that left with the Cowork route
 * would lose it without a word.
 *
 * It reads times in the browser's own zone and not in the one the page
 * was drawn in, which is UTC until the browser has said its own: a port
 * for each would open the page a second time a moment after it is shown,
 * and what was typed or opened in between would be gone.
 */
const ports = new Map<
  string,
  { user: string; port: WebCoworkPort; forget: () => void }
>();
let signedIn: string | null = null;
let shownOrg: string | null = null;

/** Drops what was read of every organization but `org`. */
function forgetOthers(org: string) {
  for (const [key, { port }] of ports) {
    const [, of] = JSON.parse(key) as [string, string];
    if (of !== org) port.forgetReads((id) => holdsUnkept(port, id));
  }
  forgetScreens();
}

/** The person's port for the organization. */
export function portFor(user: string, org: string): WebCoworkPort {
  // A server render answers many people and keeps nothing between them.
  if (typeof window === "undefined") {
    return createCoworkPort(org, { timeZone: DEFAULT_TIME_ZONE });
  }
  const key = JSON.stringify([user, org]);
  const found = ports.get(key);
  if (found) return found.port;
  const port = createCoworkPort(org, { timeZone: browserTimeZone() });
  // Unsaved writing is one person's: it is kept where the server says who.
  const watched = user ? watchDrafts(createDraftStore(user, org)) : null;
  if (watched) port.drafts = watched.drafts;
  const holds = () => holdsAny(port) || stranded(port).length > 0;
  // What a load of a newer version would lose of this port's writing.
  const forget = keepsWriting({
    held: async () => {
      if (!holds()) return "nothing";
      return (await watched?.allKept()) ? "kept" : "unkept";
    },
    words: () => (holds() ? (watched?.words() ?? "") : ""),
  });
  ports.set(key, { user, port, forget });
  return port;
}

export function usePort(user: string, org: string): WebCoworkPort {
  return useMemo(() => portFor(user, org), [user, org]);
}

// What is on its way is held by its file port, so there is one for each
// port for as long as that port is kept.
const fileDoors = new WeakMap<WebCoworkPort, FilePort>();

/** The files of the organization `port` is of. */
export function useFiles(org: string, port: WebCoworkPort): FilePort {
  return useMemo(() => {
    const held = fileDoors.get(port) ?? createFilePort(org, port);
    fileDoors.set(port, held);
    return held;
  }, [org, port]);
}

/**
 * The organization's port that holds what was left unwritten on a page
 * the reader is turned away from, or null where nothing was.
 */
export function strandedPort(org: string, id: string): WebCoworkPort | null {
  for (const [key, { port }] of ports) {
    const [, of] = JSON.parse(key) as [string, string];
    if (of !== org) continue;
    lose(port, id);
    if (stranded(port).some((one) => one.id === id)) return port;
  }
  return null;
}

/** Writes what every port holds unkept, and says whether all of it is. */
export async function keepPorts(): Promise<boolean> {
  const kept = await Promise.all(
    [...ports.values()].map(({ port }) => keepAll(port)),
  );
  return kept.every(Boolean);
}

/** Writing that no later try will keep, for the person to copy. */
export interface Written extends Stranded {
  key: string;
  discard: () => void;
}

export function strandedPorts(): Written[] {
  return [...ports].flatMap(([key, { port }]) =>
    stranded(port).map((found) => ({
      ...found,
      key: `${key}\n${found.id}`,
      discard: () => discard(port, found.id),
    })),
  );
}

/** Forgets every port but `user`'s, with what each had not kept. */
export function dropPorts(user?: string) {
  forgetScreens();
  for (const [key, held] of ports) {
    if (held.user === user) continue;
    dropAll(held.port);
    held.forget();
    ports.delete(key);
  }
}

/**
 * Stands with the console's shell: warns before the tab goes while
 * anything is not kept, drops what another person wrote here, sweeps the
 * writing the browser keeps, and drops what was read where the person or
 * the organization changes. Renders nothing.
 */
export function CoworkKeeper({ user }: { user: string | null }) {
  const router = useRouter();
  const location = useConsoleLocation();
  const org = location.kind === "org" ? location.org : undefined;
  // Another tab's sign-in is this one's too: what was written here as
  // someone else is not sent under it.
  useEffect(
    () =>
      watchAccount((account) => {
        const others = [...ports.values()].some(
          (held) => held.user && held.user !== account,
        );
        if (!others) return;
        dropPorts(account);
        router.refresh();
      }),
    [router],
  );
  // Drops every screen the browser remembers.
  useEffect(() => watchLoss(() => router.refresh()), [router]);
  useEffect(() => {
    if (org === undefined) return;
    if (shownOrg !== null && shownOrg !== org) {
      forgetOthers(org);
      // Drops every screen the browser remembers.
      router.refresh();
    }
    shownOrg = org;
  }, [org, router]);
  useEffect(() => {
    // Null where the server did not say who is signed in.
    if (user !== null) {
      if (signedIn !== null && signedIn !== user) {
        dropPorts(user);
        router.refresh();
      }
      signedIn = user;
      void sweepDrafts(user);
    }
    const warn = (event: BeforeUnloadEvent) => {
      if ([...ports.values()].some(({ port }) => holdsAny(port))) {
        event.preventDefault();
      }
    };
    addEventListener("beforeunload", warn);
    return () => removeEventListener("beforeunload", warn);
  }, [user, router]);
  return null;
}
