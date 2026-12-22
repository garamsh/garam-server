"use client";

import { useRouter } from "next/navigation";
import { useEffect, useRef, useTransition } from "react";

import { newestMessage } from "./newest-message";

/** How often a conversation is asked after in the minute after a send. */
export const JUST_SENT_MS = 2_000;

/** How often while an answer is still awaited after it. */
export const AWAITING_MS = 5_000;

/** How often otherwise, and how old the page's states may grow. */
export const RESTING_MS = 30_000;

const FIRST_MINUTE_MS = 60_000;

/**
 * Asks after the open conversation while its tab is on show, and as the
 * tab is returned to, and draws the page again once something newer was
 * said. One question is out at a time. The page is not drawn again on a
 * question that failed: the router leaves the page where a redraw fails,
 * and what is being written would go with it. Renders nothing.
 */
export function KeepFresh({
  org,
  withGrn,
  latest,
  waited,
  awaiting,
}: {
  org: string;
  withGrn: string;
  /** The newest message shown, empty for none. */
  latest: string;
  /**
   * For how long, as the page was drawn, the reader's last message had
   * no answer; null where nothing waits for one.
   */
  waited: number | null;
  /** Whether a bot known to be working is still expected to answer. */
  awaiting: boolean;
}) {
  const router = useRouter();
  const [drawing, draw] = useTransition();
  const asking = useRef(false);
  useEffect(() => {
    if (drawing) return;
    const drawn = Date.now();
    let left = false;
    let timer: number | undefined;
    const wait = () => {
      const pace =
        waited !== null && waited + Date.now() - drawn < FIRST_MINUTE_MS
          ? JUST_SENT_MS
          : awaiting
            ? AWAITING_MS
            : RESTING_MS;
      window.clearTimeout(timer);
      timer = window.setTimeout(() => void ask(), pace);
    };
    const ask = async () => {
      if (asking.current || document.visibilityState !== "visible") {
        wait();
        return;
      }
      asking.current = true;
      const newest = await newestMessage(org, withGrn).catch(() => null);
      asking.current = false;
      if (left) return;
      const old = Date.now() - drawn >= RESTING_MS;
      if (newest !== null && (newest !== latest || old)) {
        draw(() => router.refresh());
      } else {
        wait();
      }
    };
    const shown = () => {
      if (document.visibilityState === "visible") void ask();
    };
    wait();
    document.addEventListener("visibilitychange", shown);
    return () => {
      left = true;
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", shown);
    };
  }, [org, withGrn, latest, waited, awaiting, drawing, router]);
  return null;
}
