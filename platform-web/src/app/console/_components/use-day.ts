"use client";

import { useSyncExternalStore } from "react";

import type { Locale } from "@/lib/locale";

/** The reader's zone never changes under a mounted page. */
function subscribe() {
  return () => {};
}

/**
 * The day of `at` in the reader's zone. The server does not know the
 * zone, so it writes the day in UTC until the browser hydrates.
 */
export function useDay(at: string | undefined, locale: Locale): string {
  const day = (timeZone?: string) =>
    at === undefined
      ? ""
      : new Intl.DateTimeFormat(locale, {
          month: "long",
          day: "numeric",
          timeZone,
        }).format(new Date(at));
  return useSyncExternalStore(
    subscribe,
    () => day(),
    () => day("UTC"),
  );
}
