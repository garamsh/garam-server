"use client";

import { useEffect, useState } from "react";

import type { PersonalBot } from "@/features/orgs";

import { STALE_MS, STATUS_MS } from "../../_components/use-statuses";

/**
 * The person's own bots, read again while the tab is on show: they are
 * of no organization, so no organization's statuses name them. A status
 * that was not read again in STALE_MS is no longer said (ADR-0398).
 */
export function useMyBots(first: PersonalBot[]): PersonalBot[] {
  const [bots, setBots] = useState(first);
  useEffect(() => {
    let live = true;
    let readAt = Date.now();
    /** Drops the statuses that are too old to be said. */
    function expire() {
      if (live && Date.now() - readAt >= STALE_MS) {
        setBots((held) => held.map((bot) => ({ ...bot, status: undefined })));
      }
    }
    async function ask() {
      if (document.visibilityState !== "visible") return;
      // A tab hidden for long shows nothing old while it is read again.
      expire();
      try {
        const response = await fetch("/reads/my-bots", {
          signal: AbortSignal.timeout(STATUS_MS),
        });
        const read = response.ok
          ? ((await response.json()) as PersonalBot[] | null)
          : null;
        if (read && live) {
          readAt = Date.now();
          setBots(read);
          return;
        }
      } catch {
        // Not read: what is held stands until it is too old.
      }
      expire();
    }
    void ask();
    const timer = window.setInterval(ask, STATUS_MS);
    document.addEventListener("visibilitychange", ask);
    return () => {
      live = false;
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", ask);
    };
  }, []);
  return bots;
}
