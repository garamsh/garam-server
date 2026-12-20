"use client";

import { useEffect, useState } from "react";

import { reportPresence } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { cn } from "@garam/design/lib/utils";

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
  const t = useTranslator();
  const [status, setStatus] = useState<"online" | "away">("online");
  useEffect(() => {
    const tab = Math.random().toString(36).slice(2);
    const beat = () => {
      const hidden = document.visibilityState === "hidden";
      const now = hidden ? "away" : "online";
      setStatus(now);
      markVisible(tab, !hidden);
      if (hidden && visibleElsewhere(tab)) return;
      void reportPresence(org, now);
    };
    beat();
    const timer = window.setInterval(beat, BEAT_MS);
    document.addEventListener("visibilitychange", beat);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", beat);
      markVisible(tab, false);
    };
  }, [org]);
  return (
    <span
      role="img"
      aria-label={t(`people.presence.${status}`)}
      title={t(`people.presence.${status}`)}
      data-presence={status}
      className={cn(
        "pointer-events-none absolute bottom-1 left-5 size-3 rounded-full border-2 border-sidebar",
        status === "online" ? "bg-ok" : "bg-warn",
      )}
    />
  );
}
