"use client";

import { useRouter } from "next/navigation";
import { useEffect } from "react";

import { TIME_ZONE_COOKIE, isTimeZone } from "@/lib/time-zone";

/** The zone this browser holds in its cookie, if it holds one. */
function heldZone(): string | undefined {
  return document.cookie
    .split("; ")
    .find((entry) => entry.startsWith(`${TIME_ZONE_COOKIE}=`))
    ?.slice(TIME_ZONE_COOKIE.length + 1);
}

/**
 * Tells the server this browser's time zone, so a page drawn there
 * shows a time where the reader is rather than in UTC. Where the
 * cookie is missing or names another zone, it is written and the page
 * drawn again; otherwise nothing happens. The zone is no secret and
 * names no one: it is what the browser formats every time in anyway.
 */
export function TimeZoneSync() {
  const router = useRouter();
  useEffect(() => {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (!isTimeZone(zone)) return;
    const held = heldZone();
    if (held === encodeURIComponent(zone)) return;
    document.cookie = `${TIME_ZONE_COOKIE}=${encodeURIComponent(zone)}; path=/; max-age=31536000; samesite=lax`;
    router.refresh();
  }, [router]);
  return null;
}
