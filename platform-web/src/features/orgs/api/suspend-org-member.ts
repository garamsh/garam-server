"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";

/** What suspending or resuming a member has to show: a refusal, or done. */
export type SuspendOrgMemberState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "suspended" }
  | { status: "resumed" };

const Schema = z.object({
  org: z.string().min(1),
  member: z.string().min(1),
  /** `suspend` sets the member's access aside, `resume` gives it back. */
  act: z.enum(["suspend", "resume"]),
});

/**
 * Suspends a member or resumes them (ADR-0366). The member keeps their
 * role and teams; garam refuses suspending oneself or the last owner
 * who is not suspended.
 */
export async function suspendOrgMember(
  _state: SuspendOrgMemberState,
  formData: FormData,
): Promise<SuspendOrgMemberState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    member: formData.get("member"),
    act: formData.get("act"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Name the member to suspend." };
  }

  const { org, member, act } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/members/${encodeURIComponent(member)}/suspension`,
      z.unknown(),
      { method: act === "suspend" ? "PUT" : "DELETE" },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}/people`, "layout");
  revalidatePath(`/console/orgs/${org}/members`);
  return { status: act === "suspend" ? "suspended" : "resumed" };
}
