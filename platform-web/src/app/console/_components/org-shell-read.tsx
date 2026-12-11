// Next.js exports no public test for its redirect throw; this is the
// module `redirect()` itself builds the error from.
import { isRedirectError } from "next/dist/client/components/redirect-error";

import { getSession } from "@/features/auth";
import { lookupOrgMembers } from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";

import { listConsoleOrgs } from "./console-orgs";
import { CONSOLE_SECTIONS } from "./navigation";
import { ReportOrgShell } from "./org-shell";

/** What a read answered, or null where it failed in any way. */
async function settle<T>(read: Promise<T>): Promise<T | null> {
  try {
    return await read;
  } catch (error) {
    if (isRedirectError(error)) throw error;
    return null;
  }
}

/**
 * Reads what the shell above the organization's pages needs and
 * reports it: the organization's name and the caller for Settings and
 * Starred, the caller's role for the switcher, and which sections the
 * server denies, asked in one check. The palette searches
 * by name when something is typed (`searchOrgObjects`), so no object
 * list is read here. Nothing here is a page's, so no failure reaches an
 * error or not-found boundary: a read that fails leaves its part empty,
 * and an unanswered permission check leaves every entry listed. The
 * one throw let through is the redirect to sign-in, which is the
 * session ending.
 */
export async function OrgShellRead({ org }: { org: Promise<string> }) {
  const slug = await org;
  const gated = CONSOLE_SECTIONS.filter((entry) => entry.reads);
  const checks = gated.flatMap((entry) =>
    (entry.reads ?? []).map(
      (action) => [`${entry.segment} ${action}`, { action }] as const,
    ),
  );
  const [orgs, session, members, may] = await Promise.all([
    settle(listConsoleOrgs()),
    settle(getSession()),
    settle(lookupOrgMembers(slug)),
    settle(checkPermissions(slug, Object.fromEntries(checks))),
  ]);

  const name =
    orgs?.status === "ok"
      ? orgs.orgs.find((candidate) => candidate.slug === slug)?.name
      : undefined;
  const user = session?.status === "signed-in" ? session.user : null;
  const me =
    user && members?.status === "ok"
      ? members.data.find((member) => member.userGrn === user.grn)
      : undefined;
  const hidden = gated
    .filter((entry) =>
      entry.reads?.every(
        (action) => may?.get(`${entry.segment} ${action}`) === "denied",
      ),
    )
    .map((entry) => entry.segment);

  return (
    <ReportOrgShell
      org={slug}
      name={name ?? null}
      user={user && { grn: user.grn, nickname: user.nickname }}
      role={me?.role ?? null}
      hidden={hidden}
    />
  );
}
