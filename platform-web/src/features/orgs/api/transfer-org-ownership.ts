"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";

/** What handing ownership over has to show: a refusal, or done. */
export type TransferOrgOwnershipState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "transferred" };

const Schema = z.object({
  org: z.string().min(1),
  to: z.string().min(1),
});

/**
 * Hands the caller's ownership to another member, who becomes an owner
 * while the caller takes the role that member held (ADR-0241).
 */
export async function transferOrgOwnership(
  _state: TransferOrgOwnershipState,
  formData: FormData,
): Promise<TransferOrgOwnershipState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    to: formData.get("to"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Name the member to hand over to." };
  }

  const { org, to } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/transfer-ownership`,
      z.unknown(),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ to }),
      },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}`, "layout");
  return { status: "transferred" };
}
