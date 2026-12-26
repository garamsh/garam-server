import type { WideStore } from "@garam/design/cowork/page/use-wide.ts";

/**
 * Which pages this person reads wide, kept in this browser by page and
 * never written to the page. A browser that keeps nothing reads every
 * page at its own width the next time.
 */
export function wideStore(user: string, org: string): WideStore {
  const key = (page: string) => `garam-cowork-wide:${user}:${org}:${page}`;
  return {
    read(page) {
      try {
        return localStorage.getItem(key(page)) === "1";
      } catch {
        return false;
      }
    },
    write(page, wide) {
      try {
        if (wide) localStorage.setItem(key(page), "1");
        else localStorage.removeItem(key(page));
      } catch {
        // The width then lasts as long as the screen is open.
      }
    },
  };
}
