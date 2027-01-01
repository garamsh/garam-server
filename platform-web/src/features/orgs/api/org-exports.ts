import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** One download of an organization's data (garam ADR-0484). */
export type OrgExport = components["schemas"]["OrgExport"];
type OrgExportPage = components["schemas"]["OrgExportPage"];
/** One thing that could not be put in a download. */
export type OrgExportPassed = components["schemas"]["OrgExportPassed"];
type OrgExportPassedPage = components["schemas"]["OrgExportPassedPage"];

// Neither list is closed: a page of an older release says a value added
// later in general terms.
const any = (value: unknown) => typeof value === "string";
const StateParser = z.custom<OrgExport["state"]>(any);
const KindParser = z.custom<OrgExportPassed["kind"]>(any);

const OrgExportPageParser = parserFor<OrgExportPage>()(
  z.object({
    exports: z.array(
      z.object({
        id: z.string(),
        state: StateParser,
        requestedBy: z.object({
          grn: z.string(),
          name: z.string().optional(),
        }),
        requestedAt: z.string(),
        startedAt: z.string().optional(),
        readyAt: z.string().optional(),
        failedAt: z.string().optional(),
        canceledAt: z.string().optional(),
        deletedAt: z.string().optional(),
        expiresAt: z.string().optional(),
        size: z.number().optional(),
        passedCount: z.number().optional(),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);

const OrgExportPassedPageParser = parserFor<OrgExportPassedPage>()(
  z.object({
    passed: z.array(
      z.object({
        kind: KindParser,
        id: z.string(),
        link: z.string().optional(),
        title: z.string().optional(),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);

/** The path of an organization's downloads, or of one of them. */
export function orgExportPath(org: string, id?: string): string {
  const all = `/orgs/${orgPath(org)}/exports`;
  return id === undefined ? all : `${all}/${encodeURIComponent(id)}`;
}

const after = (pageToken?: string) =>
  pageToken ? `?pageToken=${encodeURIComponent(pageToken)}` : "";

/**
 * A page of the downloads of an organization's data, newest first, for
 * an owner alone. A garam that keeps no files makes none, and says so to
 * an owner: `unconfigured`.
 */
export async function lookupOrgExports(
  org: string,
  pageToken?: string,
): Promise<RefusableRead<OrgExportPage> | { status: "unconfigured" }> {
  try {
    return await refusableRead(
      garamFetchAuthenticated(
        `${orgExportPath(org)}${after(pageToken)}`,
        OrgExportPageParser,
      ),
    );
  } catch (error) {
    if (
      error instanceof GaramApiError &&
      error.reason?.code === "org_export_unconfigured"
    ) {
      return { status: "unconfigured" };
    }
    throw error;
  }
}

/** A page of what could not be put in a download, for an owner alone. */
export function lookupOrgExportPassed(
  org: string,
  id: string,
  pageToken?: string,
): Promise<RefusableRead<OrgExportPassedPage>> {
  return refusableRead(
    garamFetchAuthenticated(
      `${orgExportPath(org, id)}/passed${after(pageToken)}`,
      OrgExportPassedPageParser,
    ),
  );
}
