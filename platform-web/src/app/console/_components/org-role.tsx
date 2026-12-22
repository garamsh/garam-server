"use client";

import type { OrgRole } from "./role-label";
import { useConsoleLocation, useOrgShell } from "./org-shell";

export type { OrgRole } from "./role-label";

/**
 * The caller's role in the organization the pathname is inside, once
 * that organization's layout has reported it.
 */
export function useOrgRole(): OrgRole | undefined {
  const location = useConsoleLocation();
  return (
    useOrgShell(location.kind === "org" ? location.org : null)?.role ??
    undefined
  );
}
