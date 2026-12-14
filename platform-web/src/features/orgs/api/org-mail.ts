import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { refusableRead, type RefusableRead } from "./orgs";

/**
 * One mail an organization's administrator sent to every member, as the
 * member it reached reads it (ADR-0282).
 */
export type OrgMail = components["schemas"]["OrgMail"];
export type OrgMailList = components["schemas"]["OrgMailList"];

const OrgMailListParser = parserFor<OrgMailList>()(
  z.object({
    mail: z.array(
      z.object({
        id: z.string(),
        org: z.string(),
        orgName: z.string(),
        sender: z.string(),
        senderName: z.string(),
        subject: z.string(),
        body: z.string(),
        sentAt: z.string(),
      }),
    ),
  }),
);

/** The most mail one read answers: the platform's own limit. */
export const OrgMailLimit = 100;

/** The time and id of the oldest mail a reader holds. */
export type OrgMailCursor = { before: string; beforeId: string };

/**
 * The mail every member of any organization was sent that reached the
 * signed-in person, newest first (`/me/org-mail`, which asks for no
 * permission: it is the caller's own). A page keeps the organization's
 * own. An unanswered read is not an empty list.
 */
export function lookupMyOrgMail(
  older?: OrgMailCursor,
): Promise<RefusableRead<OrgMail[]>> {
  const query = new URLSearchParams({ limit: String(OrgMailLimit) });
  if (older) {
    query.set("before", older.before);
    query.set("beforeId", older.beforeId);
  }
  return refusableRead(
    garamFetchAuthenticated(`/me/org-mail?${query}`, OrgMailListParser).then(
      (list) => list.mail,
    ),
  );
}
