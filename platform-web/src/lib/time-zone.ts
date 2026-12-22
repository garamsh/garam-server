/** The cookie holding the IANA zone this browser reads times in. */
export const TIME_ZONE_COOKIE = "garam-tz";

/** The zone this browser reads times in, UTC where it names none. */
export function browserTimeZone(): string {
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return isTimeZone(zone) ? zone : DEFAULT_TIME_ZONE;
}

/** The zone a server page reads times in before the browser said its own. */
export const DEFAULT_TIME_ZONE = "UTC";

/** Whether a value names a zone `Intl` knows, such as `Asia/Seoul`. */
export function isTimeZone(value: string | null | undefined): value is string {
  if (!value || value.length > 64) return false;
  try {
    new Intl.DateTimeFormat("en", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}
