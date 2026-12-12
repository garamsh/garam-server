"use client";

import type { Translate } from "@/lib/messages";

import { useOrgShell } from "./org-shell";

/** A member's role in an organization, as garam names it. */
export type OrgRole = "owner" | "admin" | "member";

/** How a role is named in a language. */
export function roleLabel(t: Translate, role: OrgRole): string {
  return t(`shared.role.${role}`);
}

/**
 * The caller's role in the organization the pathname is inside, once
 * that organization's layout has reported it.
 */
export function useOrgRole(): OrgRole | undefined {
  return useOrgShell()?.role ?? undefined;
}
