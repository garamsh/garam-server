"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { companyDataHref, resumeHref } from "@/lib/company-data-address";
import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";
import { signInAgainPath } from "@/lib/sign-in-path";

import { orgExportPath } from "./org-exports";

/** What a press on a download answers with. */
export type OrgExportWrite =
  { status: "ok" } | { status: "error"; message: string };

async function write(
  org: string,
  path: string,
  method: "POST" | "DELETE",
): Promise<OrgExportWrite> {
  let answer: OrgExportWrite = { status: "ok" };
  let again = false;
  try {
    await garamFetchAuthenticated(path, z.unknown(), { method });
  } catch (error) {
    again =
      error instanceof GaramApiError && error.reason?.code === "sign_in_again";
    if (!again) answer = refusal(error);
  }
  if (again) redirect(signInAgainPath(resumeHref(org, { act: "prepare" })));
  // A refusal is of a list that changed meanwhile as often as not.
  revalidatePath(companyDataHref(org));
  return answer;
}

/**
 * Asks for a file of the organization's data. garam takes only a sign-in
 * of the last ten minutes (garam ADR-0484 decision 2): an older one is
 * sent to sign in and back to the page, which goes on with the press.
 */
export async function prepareOrgExport(org: string): Promise<OrgExportWrite> {
  return write(org, orgExportPath(org), "POST");
}

/** Cancels a download that is being prepared. */
export async function cancelOrgExport(
  org: string,
  id: string,
): Promise<OrgExportWrite> {
  return write(org, `${orgExportPath(org, id)}/cancellation`, "POST");
}

/** What the dialog that deletes a file shows. */
export type DeleteOrgExportState = { status: "idle" } | OrgExportWrite;

/** Deletes the file of a download, which ends one under way. */
export async function deleteOrgExport(
  _state: DeleteOrgExportState,
  posted: FormData,
): Promise<DeleteOrgExportState> {
  const { org, id } = z
    .object({ org: z.string().min(1), id: z.string().min(1) })
    .parse(Object.fromEntries(posted));
  return write(org, orgExportPath(org, id), "DELETE");
}
