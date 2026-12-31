import { unstable_rethrow } from "next/navigation";

import { GaramApiError, GaramUnreachableError } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator, type MessageKey } from "@/lib/messages";

/**
 * How the console's reads and writes of permission rules answer. A
 * refusal is answered as words, since a thrown error reaches the
 * browser with its message removed.
 */
export type PermissionAnswer<T> =
  { ok: true; data: T } | { ok: false; message: string };

const WHY: Record<number, MessageKey> = {
  403: "permissions.why.forbidden",
  404: "permissions.why.gone",
  409: "permissions.why.moved",
  504: "permissions.why.unreachable",
};

/** A read that answered without its data, carrying why. */
export class UnreadError extends Error {
  constructor(readonly status: "forbidden" | "unreachable") {
    super(status);
  }
}

const UNREAD: Record<UnreadError["status"], MessageKey> = {
  forbidden: "permissions.why.forbidden",
  unreachable: "permissions.why.unreachable",
};

export async function answer<T>(
  made: () => Promise<T>,
): Promise<PermissionAnswer<T>> {
  try {
    return { ok: true, data: await made() };
  } catch (error) {
    const t = translator(await readLocale());
    if (error instanceof UnreadError) {
      return { ok: false, message: t(UNREAD[error.status]) };
    }
    if (error instanceof GaramUnreachableError) {
      return { ok: false, message: t("permissions.why.unreachable") };
    }
    if (error instanceof GaramApiError) {
      // The policy service parses the rule, and says what is wrong.
      if (error.status === 400) return { ok: false, message: error.message };
      const said =
        error.reason?.code === "org.busy"
          ? "console.refusal.reason.org_busy"
          : WHY[error.status];
      if (said) return { ok: false, message: t(said) };
    }
    unstable_rethrow(error);
    console.error(error);
    return { ok: false, message: t("permissions.why.failed") };
  }
}
