"use client";

import { useEffect, useState } from "react";

/**
 * A read the server did not wait for: `until` stands for it while it is
 * on its way. One read before stays while its next is on its way.
 */
export function useLater<T>(from: T | Promise<T>, until: T): [T, boolean] {
  const [got, setGot] = useState<{ value: T }>();
  const later =
    typeof (from as { then?: unknown } | null | undefined)?.then === "function";
  useEffect(() => {
    if (!later) return;
    let going = true;
    void (from as Promise<T>).then((value) => {
      if (going) setGot({ value });
    });
    return () => {
      going = false;
    };
  }, [from, later]);
  if (!later) return [from as T, false];
  return got ? [got.value, false] : [until, true];
}
