"use client";

import { createContext, use, useState } from "react";

/** How much of a conversation's page the server could read. */
export type Drawn = "whole" | "partial" | "failed";

const Failed = createContext(false);

/** Whether the conversation on show is owed a redraw, the last one having failed. */
export function useRedrawOwed(): boolean {
  return use(Failed);
}

/**
 * Keeps an open conversation on show, and with it what is being written,
 * where a redraw of the page could not read it. A redraw that read the
 * messages and missed something beside them, as the bot's state, is
 * shown only for a newer message. With nothing to keep, what the server
 * drew is shown, or the error it threw reaches the console's boundary.
 * It is keyed by the conversation, so none is kept for another.
 */
export function KeepThread({
  drawn,
  latest,
  failure,
  children,
}: {
  drawn: Drawn;
  /** The newest message drawn, empty for none. */
  latest: string;
  /** Rejects with what the page threw, where it did. */
  failure?: Promise<never>;
  children?: React.ReactNode;
}) {
  const [held, setHeld] = useState<{
    drawn: Drawn;
    latest: string;
    children: React.ReactNode;
  } | null>(null);
  const failed = drawn === "failed";
  const keep =
    held !== null &&
    (failed ||
      (drawn === "partial" &&
        held.drawn === "whole" &&
        held.latest === latest));
  if (!keep && !failed && held?.children !== children) {
    setHeld({ drawn, latest, children });
  }
  if (!keep && failure) use(failure);
  return <Failed value={failed}>{keep ? held.children : children}</Failed>;
}
