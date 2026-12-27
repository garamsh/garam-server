import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";
import { viaPolicyService } from "./policies";

/**
 * One record of the policy service's audit, read through garam's relay
 * (ADR-0176): a policy write, the denials of one request collapsed
 * with a count, the denials of a day that overflowed, or the trials of
 * an unsaved policy (ADR-0441). It holds no policy text, no context and
 * no token.
 */
export type AuditRecord = components["schemas"]["AuditRecord"];
/** What an audit record is. */
export type AuditRecordKind = components["schemas"]["AuditRecordKind"];
/** A page of records, newest first, with the token reading the next. */
export type AuditRecordPage = components["schemas"]["AuditRecordPage"];

const AuditRecordParser = parserFor<AuditRecord>()(
  z.object({
    id: z.number().int(),
    kind: z.enum(["write", "denial", "denial-overflow", "trial"]),
    firstAt: z.string(),
    lastAt: z.string(),
    count: z.number().int().min(1),
    service: z.string(),
    subject: z.string(),
    action: z.string(),
    resource: z.string(),
    outcome: z.string(),
    policyIds: z.array(z.string()),
    versionFrom: z.number().int(),
    versionTo: z.number().int(),
    nameFrom: z.string().optional(),
    nameTo: z.string().optional(),
    day: z.string().optional(),
    trial: z
      .object({
        by: z.string(),
        now: z.enum(["allow", "deny", "unknown"]),
        applied: z.enum(["allow", "deny", "unknown"]),
      })
      .optional(),
  }),
);

const AuditRecordPageParser = parserFor<AuditRecordPage>()(
  z.object({
    records: z.array(AuditRecordParser),
    nextPageToken: z.string().min(1).optional(),
  }),
);

/**
 * An organization's audit records, a page at a time, newest first.
 * Reading them is the policy service's decision on `iam:audit.read`, so
 * a refusal is a state of its own, and a page reading this also reads
 * the organization, whose refusal stays not-found (ADR-0011).
 * `pageToken` is the previous page's `nextPageToken`. With `policy`,
 * only the writes of that policy are read.
 */
export function listAuditRecords(
  org: string,
  pageToken?: string,
  policy?: string,
): Promise<RefusableRead<AuditRecordPage>> {
  const asked = new URLSearchParams({
    ...(pageToken && { pageToken }),
    ...(policy && { policy }),
  }).toString();
  const query = asked && `?${asked}`;
  return refusableRead(
    viaPolicyService(
      garamFetchAuthenticated(
        `/orgs/${orgPath(org)}/audit-records${query}`,
        AuditRecordPageParser,
      ),
    ),
  );
}
