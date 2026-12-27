"use client";

import { useEffect, useSyncExternalStore } from "react";

import type { FaceStatus } from "@/features/orgs";
import { holdLooks } from "@/hooks/use-held-look";
import { useTranslator } from "@/lib/messages/locale-context";
import type { AnsweredLook } from "@garam/design/lib/bot-look";

export const STATUS_MS = 30_000;
/** How long a status that is not read again is still shown (ADR-0398). */
export const STALE_MS = 90_000;

type Answered = {
  who: Record<string, FaceStatus>;
  /** Why a cluster's bot stands so, by GRN. */
  why: Record<string, string>;
  /** The look chosen for a cluster's bot, by GRN. */
  looks?: Record<string, AnsweredLook>;
};
type Read = Answered & { at: number };

const NONE: Readonly<Record<string, Read>> = {};

// One store for every list on the screen, so that each organization is
// read once however many of them show it.
let reads = NONE;
const listeners = new Set<() => void>();
const watched = new Map<string, number>();
const asking = new Set<string>();
let stop: (() => void) | null = null;

function keep(next: Record<string, Read>) {
  reads = next;
  for (const listener of listeners) listener();
}

/** Drops what is too old to be shown, whether or not a read answers. */
function expire() {
  const now = Date.now();
  const fresh = Object.entries(reads).filter(
    ([, read]) => now - read.at < STALE_MS,
  );
  if (fresh.length < Object.keys(reads).length) {
    keep(Object.fromEntries(fresh));
  }
}

/** One read of an organization's statuses; null where not answered. */
export async function readStatuses(org: string): Promise<Answered | null> {
  const response = await fetch(
    `/reads/statuses?org=${encodeURIComponent(org)}`,
    { signal: AbortSignal.timeout(STATUS_MS) },
  );
  return response.ok ? ((await response.json()) as Answered | null) : null;
}

async function ask(org: string) {
  if (asking.has(org)) return;
  asking.add(org);
  try {
    const answered = await readStatuses(org);
    if (answered) {
      keep({ ...reads, [org]: { at: Date.now(), ...answered } });
      if (answered.looks) holdLooks(answered.looks);
      window.setTimeout(expire, STALE_MS);
    }
  } catch {
    // Not read: what is held stands until it expires.
  } finally {
    asking.delete(org);
  }
}

function askAll() {
  if (document.visibilityState !== "visible") return;
  expire();
  for (const org of watched.keys()) void ask(org);
}

function watch(orgs: readonly string[]) {
  if (!stop) {
    const timer = window.setInterval(askAll, STATUS_MS);
    document.addEventListener("visibilitychange", askAll);
    stop = () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", askAll);
    };
  }
  for (const org of orgs) {
    const count = watched.get(org) ?? 0;
    watched.set(org, count + 1);
    if (count === 0) void ask(org);
  }
  return () => {
    for (const org of orgs) {
      const count = (watched.get(org) ?? 1) - 1;
      if (count > 0) watched.set(org, count);
      else watched.delete(org);
    }
    if (watched.size === 0) {
      stop?.();
      stop = null;
    }
  };
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** Drops what was read, for one who is not the same caller. */
export function forgetStatuses() {
  reads = NONE;
  asking.clear();
}

/** A bot declared on a cluster, by the id the backend gives it. */
const CLUSTER_BOT = /\/iam\/bot\/decl-/;

export const isClusterBot = (grn: string) => CLUSTER_BOT.test(grn);

/**
 * How someone stands in an organization, read again while the tab is on
 * show; undefined where that is not known. One who is not listed by an
 * organization that was read is offline. A cluster's bot always stands
 * somehow: offline while nothing is known of it, and `useStandingWhy`
 * says why.
 */
export function useStatuses(orgs: readonly string[]) {
  const held = useSyncExternalStore(
    subscribe,
    () => reads,
    () => NONE,
  );
  const asked = [...new Set(orgs)].sort().join(",");
  useEffect(() => (asked ? watch(asked.split(",")) : undefined), [asked]);
  return (org: string, grn: string): FaceStatus | undefined =>
    held[org]?.who[grn] ??
    (held[org] || isClusterBot(grn) ? "offline" : undefined);
}

/**
 * The words for why a cluster's bot stands as it does, from what
 * `useStatuses` has read; undefined for anyone else.
 */
export function useStandingWhy(grn: string): string | undefined {
  const t = useTranslator();
  const why = useSyncExternalStore(
    subscribe,
    () => Object.values(reads).find((read) => read.why[grn])?.why[grn],
    () => undefined,
  );
  return isClusterBot(grn)
    ? (why ?? t("console.agentStatus.notChecked"))
    : undefined;
}
