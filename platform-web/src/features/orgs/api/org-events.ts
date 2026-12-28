import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * One thing that happened in an organization beyond its audit records:
 * a member joined, an invitation was accepted, a registered bot was
 * registered or ended, mail went to every member (ADR-0282), an org
 * bot's calls reached a limit of a model route (garam#3103), or an app
 * of another organization is no longer installed (garam-server
 * ADR-0422).
 */
export type OrgEvent = components["schemas"]["OrgEvent"];
/** What an organization event is. */
export type OrgEventKind = OrgEvent["kind"];
export type OrgEventList = components["schemas"]["OrgEventList"];

// The kinds this build says in words. A newer server answers more, and
// such a row is left out rather than failing the page.
const KINDS = [
  "member_joined",
  "invitation_accepted",
  "bot_registered",
  "bot_ended",
  "mail_sent",
  "bot_model_limit",
  "app_deleted",
  "app_unpublished",
  "app_owner_deleted",
] as const satisfies readonly OrgEventKind[];

const isKnown = (kind: string): kind is (typeof KINDS)[number] =>
  (KINDS as readonly string[]).includes(kind);

const OrgEventListParser = parserFor<OrgEventList>()(
  z.object({
    events: z
      .array(
        z.object({
          id: z.string(),
          kind: z.string(),
          who: z.string(),
          whoName: z.string(),
          detail: z.string(),
          at: z.string(),
          botsLeft: z.number().optional(),
        }),
      )
      .transform((events) =>
        events.flatMap((event) =>
          isKnown(event.kind) ? [{ ...event, kind: event.kind }] : [],
        ),
      ),
    nextPageToken: z.string().optional(),
  }),
);

/**
 * A page of an organization's events, newest first (`iam:event.read`,
 * an administrator's). A refusal is said as one, and an unanswered read
 * is not an empty list. `pageToken` is the previous page's
 * `nextPageToken`.
 */
export function lookupOrgEvents(
  org: string,
  pageToken?: string,
): Promise<RefusableRead<OrgEventList>> {
  const query = pageToken ? `?pageToken=${encodeURIComponent(pageToken)}` : "";
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/events${query}`,
      OrgEventListParser,
    ),
  );
}
