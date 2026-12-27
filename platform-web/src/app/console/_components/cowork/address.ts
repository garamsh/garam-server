"use client";

import { VIEWS } from "@garam/design/cowork/editor/keys.ts";
import type { ViewType } from "@garam/design/cowork/port/model.ts";

import {
  useAddressItem,
  useAddressValue,
  writeAddress,
} from "@/hooks/use-address";

/**
 * The view the page's pages are looked at in: the one the address names,
 * else the one the page opens with. A view it does not know is none.
 */
export function useAddressedView(page: { view: ViewType } | null) {
  const asked = useAddressValue("view");
  const named = VIEWS.find((view) => view === asked);
  return {
    view: named ?? page?.view,
    // Whether one was picked, which shows the view before the page holds
    // any other.
    picked: named !== undefined,
    showView: (view: ViewType) => writeAddress({ view }, "push"),
  };
}

/** Whether the page's history is open, and what opens and closes it. */
export function useAddressedHistory() {
  const { value, open, close } = useAddressItem("history");
  return { open: value !== null, show: () => open("1"), close };
}
