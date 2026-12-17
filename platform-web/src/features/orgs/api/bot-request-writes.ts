"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import type { RegistrationState } from "./registration-writes";

/** The words of the request's language, for a refusal this module words itself. */
async function words() {
  return translator(await readLocale());
}

/**
 * Asks a member to create a bot the organization will own, with the
 * SOUL it wants. The SOUL cannot be revised once sent (ADR-0257).
 */
export async function requestBotCreation(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      user: z.string().min(1),
      name: z.string().trim().min(1).max(100),
      soul: z.string().trim().min(1).max(65536),
    })
    .safeParse({
      org: formData.get("org"),
      user: formData.get("user"),
      name: formData.get("name"),
      soul: formData.get("soul"),
    });
  if (!parsed.success) {
    return {
      status: "error",
      message: (await words())("botRequests.askRefused"),
    };
  }

  const { org, user, name, soul } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/bot-creation-requests`,
      z.unknown(),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          user,
          name,
          soul,
        } satisfies components["schemas"]["BotCreationAsk"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}/registered-bots`, "layout");
  return { status: "done" };
}

/** Takes back a request the member has not answered. */
export async function withdrawBotCreationRequest(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({ org: z.string().min(1), request: z.string().min(1) })
    .safeParse({
      org: formData.get("org"),
      request: formData.get("request"),
    });
  if (!parsed.success) {
    return {
      status: "error",
      message: (await words())("botRequests.withdrawRefused"),
    };
  }

  const { org, request } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/bot-creation-requests/${encodeURIComponent(request)}/withdraw`,
      z.unknown(),
      { method: "POST" },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}/registered-bots`, "layout");
  return { status: "done" };
}
