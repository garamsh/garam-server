import type { Translate } from "@/lib/messages";

/** The calendar day an instant falls on in a zone, "2026-12-22". */
export function dayOf(at: string, timeZone: string): string {
  return new Intl.DateTimeFormat("en-CA", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone,
  }).format(new Date(at));
}

/** The clock of an instant in a zone, "10:31". */
export function clockOf(at: string, timeZone: string): string {
  return new Intl.DateTimeFormat("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone,
  }).format(new Date(at));
}

/**
 * A day as a chat names it: today, yesterday, else its date, with the
 * year where it is another one. `now` is passed in, so the server and
 * the browser that hydrates its page name one day alike.
 */
export function dayName(
  at: string,
  {
    now,
    timeZone,
    locale,
    t,
  }: { now: string; timeZone: string; locale: string; t: Translate },
): string {
  const day = dayOf(at, timeZone);
  const today = dayOf(now, timeZone);
  // Both are dates alone, so a zone's summer time moves neither.
  const past = (Date.parse(today) - Date.parse(day)) / 86_400_000;
  if (past === 0) return t("chat.today");
  if (past === 1) return t("chat.yesterday");
  return new Intl.DateTimeFormat(locale, {
    ...(day.slice(0, 4) === today.slice(0, 4) ? {} : { year: "numeric" }),
    month: "short",
    day: "numeric",
    timeZone,
  }).format(new Date(at));
}
