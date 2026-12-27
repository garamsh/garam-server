"use client";

import { useEffect, useState } from "react";

import type { PersonalBot } from "@/features/orgs";
import { backingOff } from "@/lib/backing-off";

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
      if (document.visibilityState !== "visible") return true;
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
          return true;
        }
      } catch {
        // Not read: what is held stands until it is too old.
      }
      expire();
      return false;
    }
    const turn = backingOff(ask);
    void turn();
    // What is too old is dropped at every turn, asked or not.
    const timer = window.setInterval(() => {
      expire();
      void turn();
    }, STATUS_MS);
    const returned = () => void turn(true);
    document.addEventListener("visibilitychange", returned);
    return () => {
      live = false;
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", returned);
    };
  }, []);
  return bots;
}
