"use client";

import { useEffect, useRef, useState } from "react";

import { useHydrated } from "@/hooks/use-hydrated";

// What each screen read again in this tab was answered, and which have
// been on show, by the stamp the server drew each with. Both live in the
// tab's memory alone.
const read = new Map<string, React.ReactNode>();
const drawn = new Set<string>();

/** Drops every screen read again, on a loss of access or of account. */
export function forgetScreens() {
  read.clear();
  drawn.clear();
}

/**
 * A screen the browser may draw again from what it remembers (a page's
 * `unstable_dynamicStaleTime`). The screen a document arrived with is as
 * the server just answered it; one put up by the router may be old, and
 * `again` reads it anew behind what is shown. A server action reads it,
 * so that no other remembered screen is dropped.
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
  const up = useRef(false);
  const asked = useRef<string>(null);
  const ask = useRef(again);
  useEffect(() => {
    ask.current = again;
  }, [again]);
  useEffect(() => {
    const first = !up.current;
    up.current = true;
    if (asked.current === stamp) return;
    asked.current = stamp;
    // A screen already on show takes a new stamp from a new answer.
    const old = drawn.has(stamp) || (first && routed);
    drawn.add(stamp);
    if (!old) return;
    ask.current().then(
      (view) => {
        // Forgotten while it was read: nothing of it is kept.
        if (!drawn.has(stamp)) return;
        read.set(stamp, view);
        setShown({ stamp, view });
      },
      // What is on the screen stays until a read answers.
      () => {},
    );
  }, [stamp, routed]);
  return (shown.stamp === stamp && (shown.view ?? read.get(stamp))) || children;
}
