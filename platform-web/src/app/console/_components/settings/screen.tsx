"use client";

import { usePathname, useSearchParams } from "next/navigation";
import { useCallback } from "react";

import { SettingsProvider } from "@garam/design/settings/env.tsx";
import { useShownRow } from "@garam/design/settings/frame.tsx";

import { useSettingsEnv } from "./env";

/** The query that names the row looking through the settings picked. */
export const ROW_QUERY = "row";

/**
 * A screen of the settings: what its shared parts ask of the console,
 * and the row the search led to, brought into view once it is drawn.
 */
export function SettingsScreen({ children }: { children: React.ReactNode }) {
  const env = useSettingsEnv();
  const path = usePathname();
  const row = useSearchParams().get(ROW_QUERY) ?? undefined;
  const shown = useCallback(
    () => window.history.replaceState(null, "", path),
    [path],
  );
  const root = useShownRow(row, shown);
  return (
    <SettingsProvider env={env}>
      {/* An organization's screens take the frame's whole width
        (console.css); a person's own settings keep their column. */}
      <div
        ref={root}
        data-console-sheet={path.startsWith("/console/orgs/") ? "" : undefined}
      >
        {children}
      </div>
    </SettingsProvider>
  );
}
