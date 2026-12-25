"use client";

import { createContext, use, useMemo, useState } from "react";

/** The message the next one is going to quote. */
export type Quoting = { id: string; author: string; text: string };

const Replying = createContext<{
  quoting?: Quoting;
  quote: React.Dispatch<React.SetStateAction<Quoting | undefined>>;
}>({ quote: () => {} });

/**
 * The reply being written in one chat: chosen at a message of the
 * transcript and sent from the box under it.
 */
export function ReplyKeeper({ children }: { children: React.ReactNode }) {
  const [quoting, quote] = useState<Quoting>();
  const value = useMemo(() => ({ quoting, quote }), [quoting]);
  return <Replying value={value}>{children}</Replying>;
}

export function useReplying() {
  return use(Replying);
}
