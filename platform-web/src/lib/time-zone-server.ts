import "server-only";

import { cookies } from "next/headers";

import { DEFAULT_TIME_ZONE, TIME_ZONE_COOKIE, isTimeZone } from "./time-zone";

/**
 * The zone the reader's browser reads times in, which `TimeZoneSync`
 * writes to a cookie; UTC until it has. A server page formats a
 * schedule's time in it, as the desktop does in its own PC's zone.
 */
export async function readTimeZone(): Promise<string> {
  const chosen = (await cookies()).get(TIME_ZONE_COOKIE)?.value;
  return isTimeZone(chosen) ? chosen : DEFAULT_TIME_ZONE;
}
