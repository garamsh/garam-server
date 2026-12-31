import { GaramApiError } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

/**
 * What garam's refusal of a change to an organization others are
 * changing reads as, and nothing for any other error. It is a 409 that
 * says nothing of what was asked: nothing was done, and the same
 * request may be sent again (ADR-0473 decision 7).
 */
export async function orgBusy(error: unknown): Promise<string | undefined> {
  if (!(error instanceof GaramApiError) || error.reason?.code !== "org.busy") {
    return undefined;
  }
  return translator(await readLocale())("console.refusal.reason.org_busy");
}
