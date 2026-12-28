import type { Words } from "./words";

/** A time of day where it is today, else the day. */
export function when(at: number, now: number, words: Words): string {
  const day = (t: number) => new Date(t).toDateString();
  const lang = document.documentElement.lang || undefined;
  if (day(at) === day(now)) {
    return new Intl.DateTimeFormat(lang, {
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    }).format(at);
  }
  // Noon, so that a day of 23 or 25 hours is still the one before.
  const noon = new Date(now).setHours(12, 0, 0, 0);
  if (day(at) === day(noon - 24 * 60 * 60 * 1000)) return words.yesterday;
  return new Intl.DateTimeFormat(lang, {
    month: "short",
    day: "numeric",
  }).format(at);
}
