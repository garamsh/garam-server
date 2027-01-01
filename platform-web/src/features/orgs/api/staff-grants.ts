import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** What an owner allowed garam's staff to read (garam ADR-0484). */
export type StaffGrant = components["schemas"]["StaffGrant"];
type StaffGrantPage = components["schemas"]["StaffGrantPage"];
/** What of a team or a project is opened. */
export type StaffGrantOpens = components["schemas"]["StaffGrantOpens"];

const Person = z.object({ grn: z.string(), name: z.string().optional() });

// Neither list is closed: a page of an older release offers to end a
// grant whose state it does not know.
const any = (value: unknown) => typeof value === "string";
const State = z.custom<StaffGrant["state"]>(any);
const Opens = z.array(z.custom<StaffGrantOpens>(any));

const PageParser = parserFor<StaffGrantPage>()(
  z.object({
    grants: z.array(
      z.object({
        id: z.string(),
        state: State,
        allowedBy: Person.optional(),
        reason: z.string().optional(),
        startedAt: z.string().optional(),
        endsAt: z.string(),
        endedAt: z.string().optional(),
        endedBy: Person.optional(),
        groups: z
          .array(
            z.object({
              group: z.string(),
              name: z.string().optional(),
              opens: Opens,
            }),
          )
          .optional(),
        projects: z
          .array(
            z.object({
              project: z.string(),
              name: z.string().optional(),
              opens: Opens,
            }),
          )
          .optional(),
        tasks: z
          .array(z.object({ id: z.string(), title: z.string().optional() }))
          .optional(),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);

/** The path of an organization's grants to garam's staff, or of one. */
export function staffGrantPath(org: string, id?: string): string {
  const all = `/orgs/${orgPath(org)}/staff-grants`;
  return id === undefined ? all : `${all}/${encodeURIComponent(id)}`;
}

/**
 * The latest grants to garam's staff, newest first, for an owner alone.
 * `unoffered` is a garam that offers staff no access: it answers 404, and
 * no screen speaks of it then (ADR-0484 decision 6).
 */
export async function lookupStaffGrants(
  org: string,
): Promise<RefusableRead<StaffGrant[]> | { status: "unoffered" }> {
  const read = garamFetchAuthenticated(staffGrantPath(org), PageParser).then(
    (page) => page.grants,
  );
  try {
    return { status: "ok", data: await read };
  } catch (error) {
    if (error instanceof GaramApiError && error.status === 404) {
      return { status: "unoffered" };
    }
    return refusableRead(Promise.reject(error));
  }
}
