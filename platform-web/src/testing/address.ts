import { useMemo, useSyncExternalStore } from "react";

// A component's test stands in no router, so what Next does in the
// app is done here: the query is read again as the history calls, and
// back and forward, move the address.
const listeners = new Set<() => void>();
const told = () => listeners.forEach((listener) => listener());

let patched = false;
function patch() {
  if (patched) return;
  patched = true;
  for (const name of ["pushState", "replaceState"] as const) {
    const moved = window.history[name].bind(window.history);
    window.history[name] = (...args) => {
      moved(...args);
      told();
    };
  }
  window.addEventListener("popstate", told);
}

function subscribe(listener: () => void) {
  patch();
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

const search = () => window.location.search;

/**
 * `useSearchParams` of the address jsdom holds. The server renders a
 * page for its query, so the page hydrates with it.
 */
export function useWindowSearchParams(): URLSearchParams {
  const query = useSyncExternalStore(subscribe, search, search);
  return useMemo(() => new URLSearchParams(query), [query]);
}

/** `usePathname` of the address jsdom holds. */
export function useWindowPathname(): string {
  return useSyncExternalStore(
    subscribe,
    () => window.location.pathname,
    () => "",
  );
}
