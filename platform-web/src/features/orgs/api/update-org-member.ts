"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";

/** What changing a member's role has to show: a refusal, or done. */
export type UpdateOrgMemberState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "updated" };

const Schema = z.object({
  org: z.string().min(1),
  member: z.string().min(1),
  role: z.enum(["owner", "admin", "member"]),
});

/**
 * Changes a member's role in the organization (ADR-0241). garam
 * refuses demoting the last owner and decides who may touch an owner.
 */
export async function updateOrgMember(
  _state: UpdateOrgMemberState,
  formData: FormData,
): Promise<UpdateOrgMemberState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    member: formData.get("member"),
    role: formData.get("role"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Choose the role to give." };
  }

  const { org, member, role } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/members/${encodeURIComponent(member)}`,
      z.unknown(),
      {
        method: "PATCH",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ role }),
      },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}/people`, "layout");
  return { status: "updated" };
}
