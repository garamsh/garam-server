"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";

/**
 * What the leave control has to show: nothing yet, or a refusal. Once
 * the caller has left, the organization list is the whole outcome.
 */
export type LeaveOrgState =
  { status: "idle" } | { status: "error"; message: string };

const Schema = z.object({ org: z.string().min(1) });

/**
 * Removes the caller's own membership; garam refuses the last owner
 * leaving (ADR-0241).
 */
export async function leaveOrg(
  _state: LeaveOrgState,
  formData: FormData,
): Promise<LeaveOrgState> {
  const parsed = Schema.safeParse({ org: formData.get("org") });
  if (!parsed.success) {
    return { status: "error", message: "Name the organization to leave." };
  }

  const { org } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/leave`,
      z.unknown(),
      { method: "POST" },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath("/console", "layout");
  redirect("/console/orgs");
}

/**
 * The same from the person's own profile, which stays where it is: the
 * organization goes from its list. Says why where garam refused.
 */
export async function leaveFromProfile(
  org: string,
): Promise<{ message: string } | null> {
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/leave`,
      z.unknown(),
      { method: "POST" },
    );
  } catch (error) {
    return { message: refusal(error).message };
  }
  revalidatePath("/console", "layout");
  return null;
}
