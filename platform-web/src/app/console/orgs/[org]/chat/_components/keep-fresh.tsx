"use client";

import { useRouter } from "next/navigation";
import { useEffect, useState, useTransition } from "react";

import { newestMessage, type Newest } from "@/features/orgs/actions";

import { useConnection } from "./keep-thread";

/** How often a conversation is asked after in the minute after a send. */
export const JUST_SENT_MS = 2_000;

/** How often while an answer is still awaited after it. */
export const AWAITING_MS = 5_000;

/** How often otherwise, and how old the page's states may grow. */
export const RESTING_MS = 30_000;

/**
 * How long a question may be out. Past the server's own limit, as Next.js
 * leaves the promise of an action a navigation dropped unsettled.
 */
export const GIVE_UP_MS = 7_000;

const FIRST_MINUTE_MS = 60_000;

/** The newest message, or `unanswered` where none came in time. */
async function askNewest(org: string, withGrn: string): Promise<Newest> {
  let timer: number | undefined;
  const late = new Promise<Newest>((resolve) => {
    timer = window.setTimeout(
      () => resolve({ status: "unanswered" }),
      GIVE_UP_MS,
    );
  });
  const answer = newestMessage(org, withGrn).catch((): Newest => ({
    status: "unanswered",
  }));
  const newest = await Promise.race([answer, late]);
  window.clearTimeout(timer);
  return newest;
}

/**
 * Asks after the open conversation while its tab is on show, and as the
 * tab is returned to, and draws the page again once something newer was
 * said, the conversation is gone, or the last redraw failed. One
 * question is out at a time, and redraws that go on failing are asked
 * for ever less often. The page is not drawn again on a question that
 * failed: the router leaves the page where a redraw fails, and what is
 * being written would go with it. Renders nothing.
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
  /**
   * The newest message shown, empty for none; null on an older page,
   * which nothing newer changes.
   */
  latest: string | null;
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
  const { owed, report } = useConnection();
  // How many redraws have been asked for since one last succeeded.
  const [tries, setTries] = useState(0);
  if (!owed && tries > 0) setTries(0);
  const [unanswered, setUnanswered] = useState(false);
  const unheard = unanswered || drawing;
  useEffect(() => {
    report(unheard);
    return () => report(false);
  }, [report, unheard]);
  useEffect(() => {
    if (drawing || (latest === null && !owed)) return;
    const drawn = Date.now();
    let left = false;
    // The question of an effect that is over is nobody's: a redraw may
    // drop one unanswered, and the next must not wait for it.
    let asking = false;
    let timer: number | undefined;
    const wait = () => {
      const pace =
        waited !== null && waited + Date.now() - drawn < FIRST_MINUTE_MS
          ? JUST_SENT_MS
          : awaiting || owed
            ? AWAITING_MS
            : RESTING_MS;
      window.clearTimeout(timer);
      timer = window.setTimeout(
        () => void ask(),
        Math.min(pace * 2 ** tries, RESTING_MS),
      );
    };
    const ask = async () => {
      if (asking || document.visibilityState !== "visible") {
        wait();
        return;
      }
      asking = true;
      const newest = await askNewest(org, withGrn);
      asking = false;
      if (left) return;
      const old = Date.now() - drawn >= RESTING_MS;
      setUnanswered(newest.status === "unanswered");
      if (
        newest.status === "gone" ||
        (newest.status === "ok" && (owed || newest.id !== latest || old))
      ) {
        if (owed) setTries(tries + 1);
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
    // A connection that came back may bring what was said meanwhile.
    window.addEventListener("online", shown);
    return () => {
      left = true;
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", shown);
      window.removeEventListener("online", shown);
    };
  }, [org, withGrn, latest, waited, awaiting, owed, tries, drawing, router]);
  return null;
}
