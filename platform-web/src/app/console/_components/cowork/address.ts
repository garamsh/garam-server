"use client";

import { VIEWS } from "@garam/design/cowork/editor/keys.ts";
import type { ViewType } from "@garam/design/cowork/port/model.ts";
import { useSearchParams } from "next/navigation";
import { useRef } from "react";

// What a Cowork page shows other than the page as it opens is in its
// address, so that back, reload and a shared link show it again. The
// router follows `pushState` without asking the server.
function address(name: string, value: string | null): string {
  const url = new URL(window.location.href);
  if (value === null) url.searchParams.delete(name);
  else url.searchParams.set(name, value);
  return `${url.pathname}${url.search}${url.hash}`;
}

/**
 * The view the page's pages are looked at in: the one the address names,
 * else the one the page opens with. A view it does not know is none.
 */
export function useAddressedView(page: { view: ViewType } | null) {
  const asked = useSearchParams().get("view");
  const named = VIEWS.find((view) => view === asked);
  return {
    view: named ?? page?.view,
    // Whether one was picked, which shows the view before the page holds
    // any other.
    picked: named !== undefined,
    showView: (view: ViewType) => {
      if (view === named) return;
      window.history.pushState(null, "", address("view", view));
    },
  };
}

/** Whether the page's history is open, and what opens and closes it. */
export function useAddressedHistory() {
  const open = useSearchParams().has("history");
  // Whether opening it here added the step that closing it takes back.
  const stepped = useRef(false);
  return {
    open,
    show: () => {
      if (open) return;
      stepped.current = true;
      window.history.pushState(null, "", address("history", "1"));
    },
    close: () => {
      if (!open) return;
      if (stepped.current) window.history.back();
      else window.history.replaceState(null, "", address("history", null));
      stepped.current = false;
    },
  };
}
