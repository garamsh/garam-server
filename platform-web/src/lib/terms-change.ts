/**
 * The days the texts to come take effect, as `YYYY-MM-DD`, from 00:00
 * Korean time: the new terms and privacy policy, and then the privacy
 * policy once more. The site states the same days in
 * `site-web/src/app/_components/legal-dates.ts`; the two apps share no
 * package, so a test holds them equal.
 */
export const TERMS_EFFECTIVE_DATE: string = "2027-01-04";
export const PRIVACY_EFFECTIVE_DATE: string = "2027-01-09";

/**
 * The notice a browser closes: the day, and after it the number of
 * times the text to come has changed since it was first announced, so
 * that whoever closed an earlier one sees the notice once more.
 */
export const TERMS_NOTICE = `${PRIVACY_EFFECTIVE_DATE}.1`;

/** Holds the notice this browser closed. */
export const TERMS_CLOSED_COOKIE = "garam-terms-closed";

/** The moment `date` begins in Korea. */
export function startsAt(date: string): number {
  return Date.parse(`${date}T00:00:00+09:00`);
}

/** Whether `date` has not begun in Korea yet. */
export function isAhead(date: string): boolean {
  return Date.now() < startsAt(date);
}
