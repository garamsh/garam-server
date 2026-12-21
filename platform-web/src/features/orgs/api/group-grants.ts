"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { parseGrn } from "@/lib/grn";
import type { components } from "@garam/platform-sdk-ts/api";

import { GroupParser } from "./orgs";

/** What a grant control has to show: nothing yet, a refusal, or done. */
export type GroupGrantState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "saved" };

const Grn = z.string().refine((value) => parseGrn(value) !== null);

const PutSchema = z.object({
  org: z.string().min(1),
  group: z.string().min(1),
  resource: Grn,
  role: z.enum(["admin", "member"]),
});

const DeleteSchema = PutSchema.omit({ role: true });

/** Where the team's page and the list that shows its grants live. */
function revalidateTeam(org: string, group: string) {
  revalidatePath(`/console/orgs/${org}/teams/${group}`);
  revalidatePath(`/console/orgs/${org}/teams`);
}

/**
 * Gives the team a role on its organization or one of its projects, or
 * changes the role it holds there: a team holds one role per resource
 * (ADR-0363). garam answers once the policy service holds the grant, so
 * the team's members are allowed by it when the page reloads.
 */
export async function putGroupGrant(
  _state: GroupGrantState,
  formData: FormData,
): Promise<GroupGrantState> {
  const parsed = PutSchema.safeParse({
    org: formData.get("org"),
    group: formData.get("group"),
    resource: formData.get("resource"),
    role: formData.get("role"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Choose what to give and the role." };
  }

  const { org, group, resource, role } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/groups/${encodeURIComponent(group)}/grants`,
      GroupParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          resourceGrn: resource,
          role,
        } satisfies components["schemas"]["GroupGrantPut"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidateTeam(org, group);
  return { status: "saved" };
}

/**
 * Takes a team's role on one resource back. Its members lose what the
 * role gave them once garam answers; what they hold from elsewhere
 * stays.
 */
export async function deleteGroupGrant(
  _state: GroupGrantState,
  formData: FormData,
): Promise<GroupGrantState> {
  const parsed = DeleteSchema.safeParse({
    org: formData.get("org"),
    group: formData.get("group"),
    resource: formData.get("resource"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Name the access to remove." };
  }

  const { org, group, resource } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/groups/${encodeURIComponent(group)}/grants/${encodeURIComponent(resource)}`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidateTeam(org, group);
  return { status: "saved" };
}
