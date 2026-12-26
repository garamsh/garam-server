import type { LayoutStore } from "@garam/design/cowork/folder/use-layout.ts";

/**
 * How this person looks at each folder, as cards or a list, kept in
 * this browser and never written to the page (ADR-0440 decision 2).
 */
export function layoutStore(user: string, org: string): LayoutStore {
  const key = (page: string) => `garam-cowork-layout:${user}:${org}:${page}`;
  return {
    read(page) {
      try {
        const kept = localStorage.getItem(key(page));
        return kept === "cards" || kept === "list" ? kept : undefined;
      } catch {
        return undefined;
      }
    },
    write(page, layout) {
      try {
        localStorage.setItem(key(page), layout);
      } catch {
        // The choice then lasts as long as the screen is open.
      }
    },
  };
}
