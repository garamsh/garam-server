import type { SortStore } from "@garam/design/cowork/collection/use-shown-sort.ts";
import type { ViewSort } from "@garam/design/cowork/port/model.ts";

const BYS: ViewSort["by"][] = ["order", "title", "changed", "type", "size"];
const key = (org: string, page: string) => `garam-cowork-sort:${org}:${page}`;

/**
 * The order picked for a page's list, kept in this browser by page
 * (ADR-0388 decision 7). A browser that keeps nothing shows the pages in
 * their own order.
 */
export function sortStore(org: string): SortStore {
  return {
    read(page) {
      try {
        const kept = JSON.parse(
          localStorage.getItem(key(org, page)) ?? "null",
        ) as ViewSort | null;
        if (!kept || !BYS.includes(kept.by)) return undefined;
        return { by: kept.by, desc: kept.desc === true };
      } catch {
        return undefined;
      }
    },
    write(page, sort) {
      try {
        localStorage.setItem(key(org, page), JSON.stringify(sort));
      } catch {
        // The order then lasts as long as the screen is open.
      }
    },
  };
}
