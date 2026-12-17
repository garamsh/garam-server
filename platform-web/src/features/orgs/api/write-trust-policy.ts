"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";

import { orgPath } from "./orgs";
import { TrustPolicySpecParser, TrustPolicyViewParser } from "./trust-policy";

/** What the trusted signers form has to show: nothing yet, a refusal, or saved. */
export type TrustPolicyWriteState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "saved" };

const PutSchema = z.object({
  org: z.string().min(1),
  policy: z
    .string()
    .min(1)
    .max(1 << 20),
});

/**
 * Keeps the form's policy as the organization's trusted signers. garam
 * hands it to each cluster whose connector may write its TrustPolicy;
 * it writes nothing on a cluster itself.
 */
export async function putTrustPolicy(
  _state: TrustPolicyWriteState,
  formData: FormData,
): Promise<TrustPolicyWriteState> {
  const parsed = PutSchema.safeParse({
    org: formData.get("org"),
    policy: formData.get("policy"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Write the trusted signers as JSON." };
  }
  let policy: z.infer<typeof TrustPolicySpecParser>;
  try {
    policy = TrustPolicySpecParser.parse(JSON.parse(parsed.data.policy));
  } catch {
    return {
      status: "error",
      message:
        "The trusted signers are not a TrustPolicy spec: requireSignature, cosign and notation.",
    };
  }
  const { org } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/trust-policy`,
      TrustPolicyViewParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(policy),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/settings`);
  return { status: "saved" };
}

/**
 * Stops keeping trusted signers for the organization. Each cluster
 * keeps the policy it holds, now its operator's to change.
 */
export async function deleteTrustPolicy(
  _state: TrustPolicyWriteState,
  formData: FormData,
): Promise<TrustPolicyWriteState> {
  const org = z.string().min(1).safeParse(formData.get("org"));
  if (!org.success) {
    return { status: "error", message: "Name the organization." };
  }
  try {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org.data)}/trust-policy`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org.data}/settings`);
  return { status: "idle" };
}
