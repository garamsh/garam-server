"use client";

import { useTranslator } from "@/lib/messages/locale-context";

/**
 * The first stop of Tab on every console page: it jumps past the rail
 * and the list column to the page itself, and shows only while focused.
 */
export function SkipLink() {
  const t = useTranslator();
  return (
    <a
      href="#main"
      className="sr-only rounded-md bg-background px-3 py-2 font-medium outline-none focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      {t("shell.skip")}
    </a>
  );
}
