"use client";

import { useSearchParams } from "next/navigation";
import { useCallback } from "react";

// What of the page is shown lives in the query of its address, so that
// back, reload and a shared link come to it again (stack-nextjs.md
// §14). Next keeps `useSearchParams` in step with the history calls,
// and asks the server nothing for them.

/** The query values to set, and as null the ones to take away. */
export type AddressChanges = Record<string, string | null>;

/** What an entry holds of the step that opened something. */
type Step = { opened: string; depth?: number };

/** The address as it stands with `changes` made to its query. */
export function addressWith(changes: AddressChanges): string {
  const url = new URL(window.location.href);
  for (const [name, value] of Object.entries(changes)) {
    if (value === null) url.searchParams.delete(name);
    else url.searchParams.set(name, value);
  }
  return `${url.pathname}${url.search}${url.hash}`;
}

/**
 * Moves the address: `push` for other content, which back returns
 * from, `replace` for a filter. An address that already says it is
 * left alone.
 */
export function writeAddress(
  changes: AddressChanges,
  how: "push" | "replace",
  state?: Step | null,
): void {
  const next = addressWith(changes);
  const { pathname, search, hash } = window.location;
  if (next === `${pathname}${search}${hash}`) return;
  // A replaced entry stays the step it was. Next's own state is left
  // out, or Next takes the call for its own and reads nothing again.
  const held = window.history.state as Partial<Step> | null;
  const kept =
    state === undefined && how === "replace" && held?.opened
      ? { opened: held.opened, depth: held.depth }
      : (state ?? null);
  window.history[`${how}State`](kept, "", next);
}

/** The query's `name`, or null where the address has none. */
export function useAddressValue(name: string): string | null {
  // Null outside the app router, as in a component's own test.
  return useSearchParams()?.get(name) ?? null;
}

/**
 * One of a fixed set of views, as `?name=` says. A value that is none
 * of them shows `fallback`, which the address leaves unsaid.
 */
export function useAddressChoice<T extends string>(
  name: string,
  choices: readonly T[],
  fallback: T,
): [T, (next: T, also?: AddressChanges) => void] {
  const asked = useAddressValue(name);
  const shown = choices.find((one) => one === asked) ?? fallback;
  const choose = useCallback(
    (next: T, also: AddressChanges = {}) =>
      writeAddress(
        { [name]: next === fallback ? null : next, ...also },
        "push",
      ),
    [name, fallback],
  );
  return [shown, choose];
}

/**
 * The one thing opened beside or over a list, as `?name=` says.
 * Opening it is a step back returns from. Closing takes that step
 * back, so that back after it does not open the thing again; an
 * address that came already open loses the query in place.
 */
export function useAddressItem(name: string): {
  value: string | null;
  open: (value: string) => void;
  close: () => void;
} {
  const value = useAddressValue(name);
  const open = useCallback(
    (next: string) => {
      const stepped = window.history.state?.opened === name;
      const there = new URL(window.location.href).searchParams.has(name);
      // Another thing takes the open one's step.
      writeAddress(
        { [name]: next },
        there ? "replace" : "push",
        !there || stepped ? { opened: name } : null,
      );
    },
    [name],
  );
  const close = useCallback(() => {
    if (!new URL(window.location.href).searchParams.has(name)) return;
    if (window.history.state?.opened === name) window.history.back();
    else writeAddress({ [name]: null }, "replace");
  }, [name]);
  return { value, open, close };
}

/**
 * A panel open beside the page, as `?name=` says which view of it. Each
 * view is a step back returns from, and closing leaves all of them.
 */
export function useAddressPanel(name: string): {
  value: string | null;
  show: (view: string) => void;
  back: (to: string) => void;
  close: () => void;
} {
  const value = useAddressValue(name);
  // How many steps the panel has added to the history where it stands.
  const depth = () =>
    window.history.state?.opened === name
      ? (window.history.state.depth as number)
      : 0;
  return {
    value,
    show(view) {
      writeAddress({ [name]: view }, "push", {
        opened: name,
        depth: depth() + 1,
      });
    },
    // The view it was opened from, or `to` where the address came so.
    back(to) {
      if (depth() > 1) window.history.back();
      else writeAddress({ [name]: to }, "replace");
    },
    close() {
      if (depth() > 0) window.history.go(-depth());
      else writeAddress({ [name]: null }, "replace");
    },
  };
}
