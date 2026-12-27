"use client";

import { createContext, useContext, useState } from "react";

const TakeCard = createContext<(content: React.ReactNode) => void>(() => {
  throw new Error("nothing outside an AuthCard takes one over");
});

/**
 * Has what is on the card take the whole of it, its title among it: a step
 * deep in a form can end in a screen of its own.
 */
export function useTakeCard() {
  return useContext(TakeCard);
}

/** The card every way in and every way to an account is drawn on. */
export function AuthCard({ children }: { children: React.ReactNode }) {
  const [taken, take] = useState<React.ReactNode>(null);
  return (
    <div className="w-full max-w-sm rounded-xl border bg-card p-6 text-sm leading-5 text-card-foreground">
      <TakeCard value={take}>{taken ?? children}</TakeCard>
    </div>
  );
}

/** The card's heading, one per step. */
export function AuthTitle({ children }: { children: React.ReactNode }) {
  return (
    <h1 className="text-[1.5rem] leading-8 font-semibold tracking-tight text-balance wrap-anywhere break-keep">
      {children}
    </h1>
  );
}
