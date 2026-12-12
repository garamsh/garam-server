"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";

/** What removing a member has to show: a refusal, or done. */
export type RemoveOrgMemberState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "removed" };

const Schema = z.object({
  org: z.string().min(1),
  member: z.string().min(1),
});

/**
 * Removes a member from the organization with their team and project
 * memberships in it (ADR-0241).
 */
export async function removeOrgMember(
  _state: RemoveOrgMemberState,
  formData: FormData,
): Promise<RemoveOrgMemberState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    member: formData.get("member"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Name the member to remove." };
  }

  const { org, member } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/members/${encodeURIComponent(member)}`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}/people`, "layout");
  return { status: "removed" };
}
