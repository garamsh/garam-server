import { EFFECTIVE_DATE } from "./legal-dates";

/** Whether a string names a day of the calendar as `YYYY-MM-DD`. */
export function isDay(value: string): boolean {
  const time = Date.parse(`${value}T00:00:00Z`);
  return !Number.isNaN(time) && new Date(time).toISOString().startsWith(value);
}

/**
 * Whether the new privacy page and terms are in effect: from 00:00
 * Korean time (UTC+9 all year) of `EFFECTIVE_DATE`. A page asks per
 * request, so the text changes on the day without a deployment. An
 * empty date is never in effect.
 */
export function inEffect(): boolean {
  return (
    isDay(EFFECTIVE_DATE) &&
    Date.now() >= Date.parse(`${EFFECTIVE_DATE}T00:00:00+09:00`)
  );
}
