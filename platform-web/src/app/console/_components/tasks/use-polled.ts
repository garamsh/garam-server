"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { TASK_CHANGED } from "@/features/orgs/actions";

/**
 * What a read answered last, read again on a clock, as the window is
 * come back to and as a task changes. A read that failed leaves what
 * was read before; no second one starts while one is out. The read is
 * started over where its identity changes.
 */
export function usePolled<T>(
  read: (() => Promise<T>) | null,
  every: number,
): { data?: T; failure?: unknown; refresh: () => void } {
  const [held, setHeld] = useState<{
    of: unknown;
    data?: T;
    failure?: unknown;
  }>({ of: null });
  const again = useRef<() => void>(() => {});
  useEffect(() => {
    if (!read) return;
    let current = true;
    let out = false;
    let asked = false;
    const run = async () => {
      if (out) {
        asked = true;
        return;
      }
      out = true;
      try {
        const data = await read();
        if (current) setHeld({ of: read, data });
      } catch (failure) {
        if (current) {
          setHeld((was) => ({
            of: read,
            data: was.of === read ? was.data : undefined,
            failure,
          }));
        }
      }
      out = false;
      if (current && asked) {
        asked = false;
        void run();
      }
    };
    const now = () => void run();
    const shown = () => {
      if (!document.hidden) now();
    };
    again.current = now;
    now();
    const timer = setInterval(shown, every);
    window.addEventListener("focus", shown);
    window.addEventListener(TASK_CHANGED, now);
    return () => {
      current = false;
      clearInterval(timer);
      window.removeEventListener("focus", shown);
      window.removeEventListener(TASK_CHANGED, now);
    };
  }, [read, every]);
  const refresh = useCallback(() => again.current(), []);
  const mine = read !== null && held.of === read;
  return {
    ...(mine && { data: held.data, failure: held.failure }),
    refresh,
  };
}
