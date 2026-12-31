"use client";

import type { ConsoleOrg } from "./navigation";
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

/**
 * The person's role in `org`: what its page reported, else what the
 * list of their organizations says, so the menu is right before that.
 */
export function roleIn(
  reported: OrgRole | null | undefined,
  orgs: readonly ConsoleOrg[] | null,
  org: string | null,
): OrgRole | null {
  return reported ?? orgs?.find((one) => one.slug === org)?.role ?? null;
}
