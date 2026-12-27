import { useMemo, useSyncExternalStore } from "react";

// `useSearchParams` as the app router answers it: of the address the
// window has, followed through `pushState` and `replaceState`.
const heard = new Set<() => void>();
const tell = () => queueMicrotask(() => heard.forEach((hear) => hear()));

for (const name of ["pushState", "replaceState"] as const) {
  const write = window.history[name].bind(window.history);
  window.history[name] = (...args) => {
    write(...args);
    tell();
  };
}
window.addEventListener("popstate", tell);

const follow = (hear: () => void) => {
  heard.add(hear);
  return () => heard.delete(hear);
};

export function useSearchParams() {
  const search = useSyncExternalStore(follow, () => window.location.search);
  return useMemo(() => new URLSearchParams(search), [search]);
}
