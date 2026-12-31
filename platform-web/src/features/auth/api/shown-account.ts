import { GaramUnreachableError, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { getSession } from "./get-session";

/**
 * Why a change asked from a screen drawn for `shown` is not made, or null
 * where the browser is still signed in to that account: another tab may
 * have signed it in to another since. No value, and a session that cannot
 * be read, make no change either.
 */
export async function refusedForShown(shown: unknown): Promise<string | null> {
  try {
    const session = await getSession();
    if (session.status === "unreachable") throw new GaramUnreachableError();
    if (session.status === "signed-in" && session.user.grn === shown) {
      return null;
    }
  } catch (error) {
    return refusal(error).message;
  }
  return translator(await readLocale())("console.account.changed");
}
