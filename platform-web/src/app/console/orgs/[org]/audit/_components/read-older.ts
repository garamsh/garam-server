"use server";

import { getOrg, listAccessLog, type AccessLogQuery } from "@/features/orgs";
import { GaramApiError } from "@/lib/garam";

import type { Notices, Older } from "./access-log";
import { noticesOf } from "./notices";
import { readWording, rowsOf } from "./rows";

/** The page of the log after the one `token` was answered with. */
export async function readOlder(
  org: string,
  query: AccessLogQuery,
  token: string,
): Promise<Older> {
  const [wording, organization] = await Promise.all([
    readWording(),
    getOrg(org),
  ]);
  let page;
  try {
    page = await listAccessLog(org, { ...query, pageToken: token });
  } catch (error) {
    // The token no longer reads: the list starts over.
    if (error instanceof GaramApiError && error.status === 400) {
      return { status: "stale" };
    }
    throw error;
  }
  const subject = wording.t("accessLog.subject");
  if (page.status !== "ok") {
    return {
      status: "failed",
      failure: wording.t(
        page.status === "forbidden"
          ? "audit.sideRefused"
          : "shared.apiUnreachableBody",
        { subject },
      ),
    };
  }
  const notices: Notices = noticesOf(page.data, wording.t);
  return {
    status: "ok",
    rows: rowsOf(
      page.data.lines,
      organization.status === "ok" ? organization.data.name : org,
      wording,
    ),
    next: page.data.nextPageToken,
    notices,
  };
}
