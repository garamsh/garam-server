import "server-only";

import { GaramApiError, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

// garam names a host outside the organization's list only in the words
// of its 400; it sends no reason code with it.
const UNLISTED_HOST = /names the host "([^"]+)"/;

/**
 * A refused write of a bot, as `refusal` reads it, save the two it has
 * no words for: a cluster whose connector is older than the write needs
 * (`cluster_update_needed`), and a declaration naming a host outside
 * the organization's `botHosts`, whose host is named.
 */
export async function botRefusal(
  error: unknown,
): Promise<{ status: "error"; message: string }> {
  if (error instanceof GaramApiError) {
    const outdated = error.reason?.code === "cluster_update_needed";
    const host =
      error.status === 400 ? UNLISTED_HOST.exec(error.message)?.[1] : undefined;
    if (outdated || host !== undefined) {
      const t = translator(await readLocale());
      return {
        status: "error",
        message: outdated
          ? t("console.refusal.reason.cluster_update_needed")
          : t("console.refusal.hostNotListed", { host: host ?? "" }),
      };
    }
  }
  return refusal(error);
}
