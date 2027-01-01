"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";
import { signInAgainPath } from "@/lib/sign-in-path";
import {
  resumeStaffAccessHref,
  staffAccessHref,
} from "@/lib/staff-access-address";
import type { components } from "@garam/platform-sdk-ts/api";

import { staffGrantPath } from "./staff-grants";

/** What an owner lets garam's staff read, for why and how long. */
export type StaffGrantRequest = components["schemas"]["StaffGrantRequest"];

/** What a press on the access of garam's staff answers with. */
export type StaffGrantWrite =
  { status: "ok" } | { status: "error"; message: string };

async function write(
  org: string,
  path: string,
  method: "POST" | "PUT" | "DELETE",
  body?: StaffGrantRequest,
): Promise<StaffGrantWrite> {
  let answer: StaffGrantWrite = { status: "ok" };
  let again = false;
  try {
    await garamFetchAuthenticated(path, z.unknown(), {
      method,
      body: body && JSON.stringify(body),
    });
  } catch (error) {
    again =
      error instanceof GaramApiError && error.reason?.code === "sign_in_again";
    if (!again) answer = refusal(error);
  }
  if (again) redirect(signInAgainPath(resumeStaffAccessHref(org)));
  // A refusal is of a grant that ended meanwhile as often as not.
  revalidatePath(staffAccessHref(org));
  return answer;
}

/**
 * Lets garam's staff read what `asked` names, or with `changed` in place
 * of that grant. garam takes only a sign-in of the last ten minutes: an
 * older one is sent to sign in and back to the page.
 */
export async function allowStaffAccess(
  org: string,
  asked: StaffGrantRequest,
  changed?: string,
): Promise<StaffGrantWrite> {
  return changed === undefined
    ? write(org, staffGrantPath(org), "POST", asked)
    : write(org, staffGrantPath(org, changed), "PUT", asked);
}

/** What the dialog that ends a grant shows. */
export type EndStaffAccessState = { status: "idle" } | StaffGrantWrite;

/** Ends a grant, which cuts what is being read under it. */
export async function endStaffAccess(
  _state: EndStaffAccessState,
  posted: FormData,
): Promise<EndStaffAccessState> {
  const { org, id } = z
    .object({ org: z.string().min(1), id: z.string().min(1) })
    .parse(Object.fromEntries(posted));
  return write(org, staffGrantPath(org, id), "DELETE");
}
