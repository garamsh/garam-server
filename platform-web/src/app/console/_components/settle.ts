// Next.js exports no public test for its redirect throw; this is the
// module `redirect()` itself builds the error from.
import { isRedirectError } from "next/dist/client/components/redirect-error";

import { logReadFailure } from "@/lib/log-read-failure";

/**
 * What a read answered, or null where it failed in any way, which is
 * logged: nothing on the page says it.
 */
export async function settle<T>(read: Promise<T>): Promise<T | null> {
  try {
    return await read;
  } catch (error) {
    if (isRedirectError(error)) throw error;
    logReadFailure(error);
    return null;
  }
}
