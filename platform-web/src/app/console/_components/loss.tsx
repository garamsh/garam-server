"use client";

import { useEffect } from "react";

import { dropPorts } from "./cowork/ports";
import { loseScreens } from "./remembered";

// Where the person was last told of a refusal, and when.
let toldOf = "";
let toldAt = 0;

/**
 * Stands in a screen that says the person was refused what it is of.
 * Forgetting reads the screen again, so one address says it once in a
 * while and never in a loop.
 */
export function Refused() {
  useEffect(() => {
    const at = window.location.href;
    if (at === toldOf && Date.now() - toldAt < 10_000) return;
    toldOf = at;
    toldAt = Date.now();
    loseScreens();
  }, []);
  return null;
}

// Whom the last answer drawn in this tab was read for.
let seen: string | null = null;

/**
 * Stands in every answer of a remembered screen, naming whom it was
 * read for. Another person than the last means the account was changed,
 * in another tab perhaps, and nothing read before is drawn again.
 */
export function SeenReader({ user }: { user: string | null }) {
  useEffect(() => {
    if (user === null) return;
    const changed = seen !== null && seen !== user;
    seen = user;
    if (!changed) return;
    dropPorts(user);
    loseScreens();
  });
  return null;
}
