import type { Translate } from "@/lib/messages";
import { MAX_FILE_BYTES } from "@/lib/upload-limits";

/** What sending a file came to: the platform's answer, or why not in words. */
export type Uploaded =
  | { ok: true; body: unknown }
  | { ok: false; tooLarge: boolean; message: string };

/**
 * Sends `file` to `url` as its own bytes, named by `?name=`. A file over
 * the limit is not sent at all. A refusal carries the words the route
 * answered it with.
 */
export async function uploadFile(url: string, file: File): Promise<Uploaded> {
  if (file.size > MAX_FILE_BYTES) {
    return { ok: false, tooLarge: true, message: "" };
  }
  let response: Response;
  try {
    response = await fetch(`${url}?name=${encodeURIComponent(file.name)}`, {
      method: "POST",
      headers: { "content-type": "application/octet-stream" },
      body: file,
    });
  } catch {
    return { ok: false, tooLarge: false, message: "" };
  }
  const body: unknown = await response.json().catch(() => undefined);
  if (response.ok) return { ok: true, body };
  const message =
    typeof body === "object" &&
    body !== null &&
    "message" in body &&
    typeof body.message === "string"
      ? body.message
      : "";
  return { ok: false, tooLarge: response.status === 413, message };
}

/** Says in words why `file` was not sent. */
export function uploadWords(
  t: Translate,
  refused: Extract<Uploaded, { ok: false }>,
  file: File,
): string {
  if (refused.tooLarge) {
    return t("shared.upload.tooLargeNamed", { name: file.name });
  }
  return refused.message === "" ? t("shared.upload.failed") : refused.message;
}
