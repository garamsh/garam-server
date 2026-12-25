"use client";

import { useSyncExternalStore } from "react";

const never = () => () => {};

/**
 * The viewer's time zone, which days are counted in; served until the
 * browser is asked, so a viewer with no zone cookie yet is not left on
 * the server's (ADR-0416).
 */
export function useViewerZone(served: string): string {
  return useSyncExternalStore(
    never,
    () => Intl.DateTimeFormat().resolvedOptions().timeZone,
    () => served,
  );
}
