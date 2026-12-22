"use client";

import { useSyncExternalStore } from "react";

import { LocalTime } from "@/components/local-time";
import type { Locale } from "@/lib/locale";
import { useLocale } from "@/lib/messages/locale-context";

const DAY = 24 * 60 * 60 * 1000;

function subscribe() {
  return () => {};
}

// As short as the desktop says it: today's to the minute, this week's
// by its weekday, an older one by its date.
function short(value: string, locale: Locale): string {
  const sent = new Date(value);
  const today = new Date().setHours(0, 0, 0, 0);
  return new Intl.DateTimeFormat(
    locale,
    sent.getTime() >= today
      ? { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }
      : sent.getTime() >= today - 6 * DAY
        ? { weekday: "short" }
        : { month: "short", day: "numeric" },
  ).format(sent);
}

/**
 * A row's moment. The server does not know the reader's zone or day, so
 * it renders the whole moment and the browser shortens it once it
 * hydrates.
 */
export function When({ value }: { value: string }) {
  const locale = useLocale();
  const shown = useSyncExternalStore(
    subscribe,
    () => short(value, locale),
    () => "",
  );
  if (!shown) return <LocalTime value={value} locale={locale} />;
  return <time dateTime={value}>{shown}</time>;
}
