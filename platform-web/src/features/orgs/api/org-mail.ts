import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { everyOrgPath, type ListHow, ListHowShape } from "./every-org";
import { refusableRead, type RefusableRead } from "./orgs";

/**
 * One mail an organization's administrator sent to every member, as the
 * member it reached reads it (ADR-0282).
 */
export type OrgMail = components["schemas"]["OrgMail"];
export type OrgMailList = components["schemas"]["OrgMailList"] & ListHow;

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
    nextPageToken: z.string().optional(),
    ...ListHowShape,
  }),
);

/**
 * A page of the mail every member of any organization was sent that
 * reached the signed-in person, newest first (`/me/org-mail`, which asks
 * for no permission: it is the caller's own): the newest page, or the
 * one `pageToken`, a page's `nextPageToken`, names. A page keeps the
 * organization's own. An unanswered read is not an empty list. `org`
 * reads that organization alone, to try again one that was slow or could
 * not be read.
 */
export function lookupMyOrgMail(
  pageToken?: string,
  org?: string,
): Promise<RefusableRead<OrgMailList>> {
  return refusableRead(
    garamFetchAuthenticated(
      everyOrgPath("/me/org-mail", pageToken, org),
      OrgMailListParser,
    ),
  );
}
