import { startTransition } from "react";

import { forgetHeld } from "@garam/design/hooks/use-held";

import { logOut } from "@/features/auth/actions";
import { dropDrafts, dropUnsent } from "@/features/orgs/actions";

import {
  dropPorts,
  keepPorts,
  strandedPorts,
  type Written,
} from "./cowork/ports";
import { sendWaitingActs } from "./undo-toast";

/** What is asked before signing out gives up writing Cowork holds. */
export interface Parting {
  written: Written[];
}

let parting: Parting | null = null;
let leaving = false;
const listeners = new Set<() => void>();

function show(next: Parting | null) {
  parting = next;
  for (const listener of listeners) listener();
}

export const readParting = () => parting;

export function watchParting(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/** Stays signed in, with what was written left as it is. */
export const stay = () => show(null);

/**
 * Signs out without what could not be saved. What the person had not
 * kept leaves with them, as does what the screens read, and the session
 * ends once the writing kept in the browser is deleted (ADR-0440).
 */
export function endSession() {
  show(null);
  dropPorts();
  dropUnsent();
  startTransition(async () => {
    await dropDrafts();
    forgetHeld();
    await logOut();
  });
}

/**
 * Signs out once what Cowork holds is saved, and asks first where it
 * cannot be.
 */
export async function signOut() {
  if (leaving) return;
  leaving = true;
  try {
    sendWaitingActs();
    if (await keepPorts()) endSession();
    else show({ written: strandedPorts() });
  } finally {
    leaving = false;
  }
}
