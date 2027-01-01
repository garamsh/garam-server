import type { Translate } from "@/lib/messages";

/**
 * A size as people read it, in the words of their language: bytes below
 * a KiB, then KiB, MiB or GiB with one decimal.
 */
export function sizeText(t: Translate, bytes: number): string {
  if (bytes < 1024) return t("shared.size.bytes", { n: bytes });
  if (bytes < 1024 * 1024) {
    return t("shared.size.kib", { n: (bytes / 1024).toFixed(1) });
  }
  if (bytes < 1024 * 1024 * 1024) {
    return t("shared.size.mib", { n: (bytes / (1024 * 1024)).toFixed(1) });
  }
  return t("shared.size.gib", { n: (bytes / 1024 ** 3).toFixed(1) });
}
