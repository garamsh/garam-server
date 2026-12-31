import { unstable_rethrow } from "next/navigation";

import { GaramApiError, GaramUnreachableError } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator, type MessageKey } from "@/lib/messages";

/**
 * How the console's reads and writes of skills (garam ADR-0429) answer.
 * A refusal is answered as words, since a thrown error
 * reaches the browser with its message removed. Nothing here logs what a
 * skill says.
 */
export type SkillAnswer<T> =
  | { ok: true; data: T }
  // Stale where the page or the version in use changed since it was
  // read.
  | { ok: false; message: string; stale?: boolean };

const WHY: Record<string, MessageKey> = {
  "org.busy": "console.refusal.reason.org_busy",
  "skill.changed": "skills.why.changed",
  "skill.too_many": "skills.why.tooMany",
  "skill.page_exists": "skills.why.pageExists",
  "skill.text": "skills.why.text",
};

export async function answer<T>(
  made: () => Promise<T>,
): Promise<SkillAnswer<T>> {
  try {
    return { ok: true, data: await made() };
  } catch (error) {
    const t = translator(await readLocale());
    if (error instanceof GaramUnreachableError) {
      return { ok: false, message: t("skills.why.unreachable") };
    }
    if (error instanceof GaramApiError) {
      const code = error.reason?.code ?? "";
      const line = error.reason?.line;
      if (code === "skill.text" && line !== undefined) {
        return {
          ok: false,
          message: t("skills.why.textLine", { line }),
          stale: false,
        };
      }
      const said = WHY[code];
      if (said) {
        return { ok: false, message: t(said), stale: code === "skill.changed" };
      }
      if (error.status === 403) {
        return { ok: false, message: t("skills.why.forbidden") };
      }
      // A server without skills, or a skill that is gone.
      if (error.status === 404) {
        return { ok: false, message: t("skills.why.gone") };
      }
    }
    // What garam said of it is for the log; a redirect goes on.
    unstable_rethrow(error);
    console.error(error);
    return { ok: false, message: t("skills.why.failed") };
  }
}

export const json = (method: string, body: unknown) => ({
  method,
  headers: { "content-type": "application/json" },
  body: JSON.stringify(body),
});
