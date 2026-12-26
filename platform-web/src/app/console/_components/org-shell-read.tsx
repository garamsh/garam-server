import { getSession } from "@/features/auth";
import { lookupOrgMembers } from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";

import { listConsoleOrgs } from "./console-orgs";
import { CONSOLE_SECTIONS } from "./navigation";
import { ReportOrgShell } from "./org-shell";
import { readChats, settle } from "./read-chats";

/**
 * Reads what the shell above the organization's pages needs and
 * reports it: the organization's name and the caller, the caller's
 * role for the sidebar's menu, and which sections the server denies,
 * asked in one check, whether the caller may apply the organization's
 * skills, and the first page of the caller's chats unless
 * the chat is denied. The palette searches
 * by name when something is typed (`searchOrgObjects`), so no object
 * list is read here. Nothing here is a page's, so no failure reaches an
 * error or not-found boundary: a read that fails leaves its part empty,
 * and an unanswered permission check leaves every entry listed. The
 * one throw let through is the redirect to sign-in, which is the
 * session ending.
 */
export async function OrgShellRead({
  org,
  chosen = false,
}: {
  org: Promise<string>;
  /** Read for the cookie's choice, on a page of no organization. */
  chosen?: boolean;
}) {
  const slug = await org;
  const gated = CONSOLE_SECTIONS.filter((entry) => entry.reads);
  const checks = gated.flatMap((entry) =>
    (entry.reads ?? []).map(
      (action) => [`${entry.segment} ${action}`, { action }] as const,
    ),
  );
  const permitted = settle(checkPermissions(slug, Object.fromEntries(checks)));
  const sections = permitted.then((may) => {
    const hidden = gated
      .filter((entry) =>
        entry.reads?.every(
          (action) => may?.get(`${entry.segment} ${action}`) === "denied",
        ),
      )
      .map((entry) => entry.segment);
    return { may, hidden };
  });
  // The chats rest on what may be read and on nothing else here.
  const [orgs, session, members, { may, hidden }, chats] = await Promise.all([
    settle(listConsoleOrgs()),
    settle(getSession()),
    settle(lookupOrgMembers(slug)),
    sections,
    sections.then(({ hidden }) =>
      hidden.includes("chat") ? null : readChats(slug),
    ),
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

  const missed =
    orgs?.status !== "ok" ||
    session?.status !== "signed-in" ||
    members === null ||
    members.status === "unreachable" ||
    may === null ||
    (chats === null && !hidden.includes("chat"));

  return (
    <ReportOrgShell
      missed={missed}
      chosen={chosen}
      org={slug}
      name={name ?? null}
      user={user && { grn: user.grn, nickname: user.nickname }}
      role={me?.role ?? null}
      hidden={hidden}
      chats={chats}
    />
  );
}
