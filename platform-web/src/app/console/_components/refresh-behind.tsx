"use client";

import { usePathname, useRouter } from "next/navigation";
import { useEffect, useRef } from "react";

/**
 * Reads a console screen again after it opened (ADR-0358). A menu
 * click shows what the router already holds, prefetched on intent or
 * kept from an earlier visit, at once; this then asks the server for
 * the screen as it is now and swaps it in place, so what was shown at
 * once is never what stays. The first screen came from the server just
 * now and is not read twice.
 */
export function RefreshBehind() {
  const pathname = usePathname();
  const router = useRouter();
  const shown = useRef(pathname);
  useEffect(() => {
    if (shown.current === pathname) return;
    shown.current = pathname;
    router.refresh();
  }, [pathname, router]);
  return null;
}
