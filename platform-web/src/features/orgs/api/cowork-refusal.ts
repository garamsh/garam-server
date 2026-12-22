import { GaramApiError } from "@/lib/garam";

// The refusals this app words itself. Any other keeps the platform's
// sentence.
const WORDED = {
  // Only this page is the person's: nothing that takes what is under it.
  "cowork.page_only": "cowork.pageOnly",
  "cowork.move_gains": "cowork.moveGains",
} as const;

/** The words of this app for a refusal, where it has its own. */
export function wordedRefusal(error: unknown) {
  const code = error instanceof GaramApiError ? error.reason?.code : undefined;
  return WORDED[code as keyof typeof WORDED];
}
