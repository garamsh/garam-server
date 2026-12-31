"use client";

import { usePathname } from "next/navigation";

import { isConsoleScreen } from "@/lib/locale";

import { isUnknownOrg, type ConsoleOrg } from "../navigation";
import { roleIn } from "../org-role";
import { useConsoleLocation, useOrgShell } from "../org-shell";
import { mayAdminister } from "../shell-menu";

/**
 * The console screen on show: one of an organization the person
 * administers. Null on the app's screens, and for a member, whose pages
 * keep the app's shell. A role not read hides nothing, since garam
 * refuses what the person may not do.
 */
export function useConsoleScreen(
  orgs: readonly ConsoleOrg[] | null,
): { org: string; segment: string; path: string } | null {
  const path = usePathname();
  const location = useConsoleLocation();
  const org = location.kind === "org" ? location.org : null;
  const shell = useOrgShell(org);
  if (location.kind !== "org" || !isConsoleScreen(path)) return null;
  if (isUnknownOrg(location, orgs)) return null;
  const role = roleIn(shell?.role, orgs, location.org);
  if (role !== null && !mayAdminister(role)) return null;
  return { org: location.org, segment: location.section.segment, path };
}
