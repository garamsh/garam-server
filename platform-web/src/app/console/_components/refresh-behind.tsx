"use client";

import { usePathname, useRouter } from "next/navigation";
import { useEffect, useRef } from "react";

// The screens that read themselves again (`Remembered`).
const REMEMBERED =
  /^\/console\/(?:inbox|chat|orgs\/[^/]+\/(?:chat|mail|teams|skills|cowork(?:\/(?!(?:trash|files|skills)$)[^/]+)?))$/;

/** How long the shell around a remembered screen may be left as it is. */
export const SHELL_KEPT_MS = 60_000;

/**
 * Reads a console screen again after it opened (ADR-0358). A menu
 * click shows what the router already holds, prefetched on intent or
 * kept from an earlier visit, at once; this then asks the server for
 * the screen as it is now and swaps it in place, so what was shown at
 * once is never what stays. The first screen came from the server just
 * now and is not read twice.
 *
 * Reading again this way drops every screen the router remembers, so a
 * screen that reads itself again is left to do that, and the shell
 * around it is read once a minute at most (ADR-0442).
 */
export function RefreshBehind() {
  const pathname = usePathname();
  const router = useRouter();
  const shown = useRef(pathname);
  const read = useRef<number>(null);
  useEffect(() => {
    read.current ??= Date.now();
    if (shown.current === pathname) return;
    shown.current = pathname;
    if (
      REMEMBERED.test(pathname) &&
      Date.now() - read.current < SHELL_KEPT_MS
    ) {
      return;
    }
    read.current = Date.now();
    router.refresh();
  }, [pathname, router]);
  return null;
}
