import { EFFECTIVE_DATE } from "./legal-dates";

/** Whether a string names a day of the calendar as `YYYY-MM-DD`. */
export function isDay(value: string): boolean {
  const time = Date.parse(`${value}T00:00:00Z`);
  return !Number.isNaN(time) && new Date(time).toISOString().startsWith(value);
}

/**
 * Whether the new text that takes effect on `day` is in effect: from
 * 00:00 Korean time (UTC+9 all year) of that day. A page asks per
 * request, so the text changes on the day without a deployment. An
 * empty date is never in effect.
 */
export function inEffect(day: string = EFFECTIVE_DATE): boolean {
  return isDay(day) && Date.now() >= Date.parse(`${day}T00:00:00+09:00`);
}
