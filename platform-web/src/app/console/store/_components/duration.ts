import type { Translate } from "@/lib/messages";

/**
 * A product's duration in the words the Store uses: whole days where
 * the hours make them, hours otherwise; empty where the maker states none.
 */
export function durationText(t: Translate, hours: number): string {
  if (hours <= 0) return "";
  if (hours === 24) return t("store.duration.oneDay");
  if (hours % 24 === 0) {
    return t("store.duration.days", { count: String(hours / 24) });
  }
  return t("store.duration.hours", { count: String(hours) });
}
