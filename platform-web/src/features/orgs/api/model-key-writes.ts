"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { ModelKeyParser } from "./model-keys";
import { orgPath } from "./orgs";

/**
 * What the model key form has to show: nothing yet, a refusal, or the
 * name of the key garam sealed. The value is never shown again.
 */
export type PutModelKeyState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "saved"; name: string };

const PutSchema = z.object({
  org: z.string().min(1),
  name: z.string().trim().min(1).max(63),
  provider: z.enum(["anthropic", "openai"]),
  value: z.string().min(1).max(8192),
  allowedModels: z.string(),
  requestsPerMinute: z.coerce.number().int().min(0),
  tokensPerDay: z.coerce.number().int().min(0),
});

/**
 * Enters or replaces a model key for the default cluster. garam seals
 * it at once for the cluster's gateway and keeps nothing that opens it
 * (ADR-0307); the value goes no further than this request.
 */
export async function putModelKey(
  _state: PutModelKeyState,
  formData: FormData,
): Promise<PutModelKeyState> {
  const parsed = PutSchema.safeParse({
    org: formData.get("org"),
    name: formData.get("name"),
    provider: formData.get("provider"),
    value: formData.get("value"),
    allowedModels: formData.get("allowedModels") ?? "",
    requestsPerMinute: formData.get("requestsPerMinute") || 0,
    tokensPerDay: formData.get("tokensPerDay") || 0,
  });
  if (!parsed.success) {
    return {
      status: "error",
      message:
        "Give the key a name, its provider and its value; a limit is 0 for none or above.",
    };
  }
  const { org, name, provider, value, requestsPerMinute, tokensPerDay } =
    parsed.data;
  const allowedModels = parsed.data.allowedModels
    .split(/[\s,]+/)
    .map((model) => model.trim())
    .filter((model) => model !== "");
  if (allowedModels.length === 0) {
    return {
      status: "error",
      message: "Name at least one model the key may be used for.",
    };
  }
  let saved: string;
  try {
    ({ name: saved } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/model-keys/${encodeURIComponent(name)}`,
      ModelKeyParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          cluster: "default",
          value,
          provider,
          allowedModels,
          limits: { requestsPerMinute, tokensPerDay },
        } satisfies components["schemas"]["ModelKeyWrite"]),
      },
    ));
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/settings`);
  return { status: "saved", name: saved };
}

/** What a delete control has to show: nothing yet, or a refusal. */
export type DeleteModelKeyState =
  { status: "idle" } | { status: "error"; message: string };

const DeleteSchema = z.object({
  org: z.string().min(1),
  name: z.string().min(1),
});

/** Deletes a model key from its cluster's gateway and from garam. */
export async function deleteModelKey(
  _state: DeleteModelKeyState,
  formData: FormData,
): Promise<DeleteModelKeyState> {
  const parsed = DeleteSchema.safeParse({
    org: formData.get("org"),
    name: formData.get("name"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Name the key to delete." };
  }
  const { org, name } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/model-keys/${encodeURIComponent(name)}`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/settings`);
  return { status: "idle" };
}
