"use client";

import { useEffect, useRef, useState } from "react";

import { useHydrated } from "@/hooks/use-hydrated";
import { unpressed } from "@/lib/stale-tab";

// What each screen read again in this tab was answered, and which have
// been on show, by the stamp the server drew each with. Both live in the
// tab's memory alone.
const read = new Map<string, React.ReactNode>();
const drawn = new Set<string>();

// How many screens are held. The one longest not on show goes first; its
// next showing reads it anew, as one never held would be.
const HELD = 20;

/** Marks `stamp` as the screen last on show. */
function onShow(stamp: string) {
  drawn.delete(stamp);
  drawn.add(stamp);
  for (const oldest of drawn) {
    if (drawn.size <= HELD) return;
    drawn.delete(oldest);
    read.delete(oldest);
  }
}

// How far this browser's clock stands from the server's, taken from the
// screen a document arrived with. Clocks are taken to agree until then.
let ahead = 0;

// A screen the server drew this long ago, and not yet on show, was
// fetched ahead of its click and may be old.
const FRESH_MS = 10_000;

/** Drops every screen read again, on a loss of access or of account. */
export function forgetScreens() {
  read.clear();
  drawn.clear();
}

const watchers = new Set<() => void>();

/** Runs `lost` each time `loseScreens` is called. */
export function watchLoss(lost: () => void): () => void {
  watchers.add(lost);
  return () => void watchers.delete(lost);
}

/**
 * The tab learnt that something it holds is no longer the person's to
 * see: drops what was read here and has the browser's own copies
 * dropped.
 */
export function loseScreens() {
  forgetScreens();
  for (const lost of watchers) lost();
}

const notThere = (error: unknown) =>
  String((error as { digest?: unknown } | null)?.digest).startsWith(
    "NEXT_HTTP_ERROR_FALLBACK",
  );

/**
 * A screen the browser may draw again from what it remembers (a page's
 * `unstable_dynamicStaleTime`). One shown before, or fetched well ahead
 * of being shown, is read anew by `again` behind what is shown. A server
 * action reads it, so that no other remembered screen is dropped. It
 * answers null where it could not read, and what is on show stays. The
 * stamp is `stamp()`'s.
 */
export function Remembered({
  stamp,
  again,
  children,
}: {
  stamp: string;
  again: () => Promise<React.ReactNode>;
  children: React.ReactNode;
}) {
  // False only while the document is taken up.
  const [routed] = useState(useHydrated());
  const [shown, setShown] = useState(() => ({ stamp, view: read.get(stamp) }));
  const [gone, setGone] = useState<{ stamp: string; error: unknown }>();
  const asked = useRef<string>(null);
  const ask = useRef(again);
  useEffect(() => {
    ask.current = again;
  }, [again]);
  useEffect(() => {
    if (asked.current === stamp) return;
    asked.current = stamp;
    // A screen already on show takes a new stamp from a new answer.
    const offset = Date.now() - Number(stamp.split("/")[0]);
    if (!routed && !drawn.size) ahead = offset;
    const old = drawn.has(stamp) || offset - ahead > FRESH_MS;
    onShow(stamp);
    if (!old) return;
    // Nobody pressed for this read: a server deployed since answers it
    // with a refusal, which is not to load the page anew.
    unpressed();
    ask.current().then(
      (view) => {
        // Forgotten while it was read: nothing of it is kept.
        if (view === null || !drawn.has(stamp)) return;
        read.set(stamp, view);
        setShown({ stamp, view });
      },
      (error) => {
        // A screen that is not there any more is not left on show. After
        // any other failure what is on it stays until a read answers.
        if (!notThere(error)) return;
        loseScreens();
        setGone({ stamp, error });
      },
    );
  }, [stamp, routed]);
  // Thrown here for the nearest not-found boundary.
  if (gone?.stamp === stamp) throw gone.error;
  return (shown.stamp === stamp && (shown.view ?? read.get(stamp))) || children;
}
