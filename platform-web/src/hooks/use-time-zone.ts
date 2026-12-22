import { useSyncExternalStore } from "react";

const subscribe = () => () => {};

/**
 * The reader's time zone. While the server's page hydrates it is the
 * zone that page was drawn in, so nothing drawn from it differs.
 */
export function useTimeZone(drawnIn: string): string {
  return useSyncExternalStore(
    subscribe,
    () => Intl.DateTimeFormat().resolvedOptions().timeZone,
    () => drawnIn,
  );
}
