"use client";

import type { OrgRole } from "./role-label";
import { useOrgShell } from "./org-shell";

export type { OrgRole } from "./role-label";

/**
 * The caller's role in the organization the pathname is inside, once
 * that organization's layout has reported it.
 */
export function useOrgRole(): OrgRole | undefined {
  return useOrgShell()?.role ?? undefined;
}
