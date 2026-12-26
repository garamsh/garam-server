/**
 * The day the new terms and privacy policy take effect, as
 * `YYYY-MM-DD`, from 00:00 Korean time. The site states the same day in
 * `site-web/src/app/_components/legal-dates.ts`; the two apps share no
 * package, so a test holds them equal.
 */
export const TERMS_EFFECTIVE_DATE: string = "2027-01-04";

/** Holds the day whose notice this browser closed. */
export const TERMS_CLOSED_COOKIE = "garam-terms-closed";

/** The moment `date` begins in Korea. */
export function startsAt(date: string): number {
  return Date.parse(`${date}T00:00:00+09:00`);
}

/** Whether `date` has not begun in Korea yet. */
export function isAhead(date: string): boolean {
  return Date.now() < startsAt(date);
}
