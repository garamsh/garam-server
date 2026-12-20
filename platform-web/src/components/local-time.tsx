"use client";

import { useSyncExternalStore } from "react";

import { formatTime } from "@/lib/format-time";
import type { Locale } from "@/lib/locale";

/** The reader's zone never changes under a mounted page. */
function subscribe() {
  return () => {};
}

/**
 * The moment to the minute, in the language and the zone given; the
 * zone is the reader's own, so it is not named.
 */
function toMinute(value: string, locale: Locale, timeZone?: string): string {
  return new Intl.DateTimeFormat(locale, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    timeZone,
  }).format(new Date(value));
}

/**
 * A moment, in the reader's language and time zone, to the minute; the
 * exact time with its zone is the title. The server does not know the
 * reader's zone, so it renders UTC and the browser renders its own once
 * it hydrates.
 */
export function LocalTime({
  value,
  locale,
}: {
  value: string;
  locale: Locale;
}) {
  const time = formatTime(value, { locale });
  const shown = useSyncExternalStore(
    subscribe,
    () => (time ? toMinute(value, locale) : ""),
    () => (time ? toMinute(value, locale, "UTC") : ""),
  );
  const exact = useSyncExternalStore(
    subscribe,
    () => time?.absolute ?? "",
    () => formatTime(value, { locale, timeZone: "UTC" })?.absolute ?? "",
  );
  if (!time) return null;
  return (
    <time dateTime={time.iso} title={exact} className="tabular-nums">
      {shown}
    </time>
  );
}
