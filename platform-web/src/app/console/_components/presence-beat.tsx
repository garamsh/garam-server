"use client";

import { useEffect } from "react";

import { reportPresence } from "@/features/orgs/actions";
import { backingOff } from "@/lib/backing-off";

/** How often the caller's status is reported: half of what a report holds. */
const BEAT_MS = 45_000;

/** Where each visible tab leaves the time it last said online, for the others. */
const SEEN_PREFIX = "garam.presence.visible.";

/**
 * Whether another tab of this browser said online within a beat and a
 * half, so a hidden tab leaves its own away unsaid and does not
 * overwrite the member's online.
 */
function visibleElsewhere(tab: string): boolean {
  try {
    const store = window.localStorage;
    for (let i = 0; i < store.length; i++) {
      const key = store.key(i);
      if (key === null || !key.startsWith(SEEN_PREFIX)) continue;
      if (key === SEEN_PREFIX + tab) continue;
      if (Date.now() - Number(store.getItem(key)) < BEAT_MS * 1.5) return true;
    }
  } catch {
    // A browser that keeps nothing reports as before.
  }
  return false;
}

function markVisible(tab: string, visible: boolean) {
  try {
    if (visible) {
      window.localStorage.setItem(SEEN_PREFIX + tab, String(Date.now()));
    } else {
      window.localStorage.removeItem(SEEN_PREFIX + tab);
    }
  } catch {
    // A browser that keeps nothing reports as before.
  }
}

/**
 * Reports that the caller is here while an organization is open, and
 * shows their own dot in the sidebar (ADR-0278): online while the tab is
 * visible, away while it is hidden. Nothing says offline when the tab
 * closes; a report holds 90 seconds, so silence ages into offline by
 * itself.
 */
export function PresenceBeat({ org }: { org: string }) {
  useEffect(() => {
    const tab = Math.random().toString(36).slice(2);
    const report = () => {
      const hidden = document.visibilityState === "hidden";
      const now = hidden ? "away" : "online";
      markVisible(tab, !hidden);
      if (hidden && visibleElsewhere(tab)) return Promise.resolve();
      return reportPresence(org, now);
    };
    const beat = backingOff(report);
    void beat();
    const timer = window.setInterval(() => void beat(), BEAT_MS);
    const turned = () => void beat(true);
    document.addEventListener("visibilitychange", turned);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", turned);
      markVisible(tab, false);
    };
  }, [org]);
  return null;
}
