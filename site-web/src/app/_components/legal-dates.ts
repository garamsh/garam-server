/**
 * The day the new terms take effect, as `YYYY-MM-DD`, from 00:00 Korean
 * time. Set it at least 7 days after the day this is deployed, 30 where
 * a change is to people's disadvantage. A test fails while it is empty.
 */
export const EFFECTIVE_DATE: string = "2027-01-04";

/** The same day for the new privacy page, which changes on its own. */
export const PRIVACY_EFFECTIVE_DATE: string = "2027-01-11";

/**
 * Every privacy page that was ever published, by the day it took effect,
 * the oldest first. All stay readable: a new day is added at the end and
 * none is taken out. The one before the last is at `/privacy/previous`,
 * and each older one at `/privacy/<day>`.
 */
export const PRIVACY_EDITIONS: readonly string[] = [
  "2026-12-21",
  "2027-01-04",
  PRIVACY_EFFECTIVE_DATE,
];
