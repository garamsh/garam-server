"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import type { RegistrationState } from "./registration-writes";

type Schemas = components["schemas"];

const Draft = z.object({
  org: z.string().min(1),
  to: z.string().min(1),
  body: z.string().trim().min(1).max(32768),
  repliedTo: z.string().optional(),
});

/** Says something to a member, a bot or a group. */
export async function postChatMessage(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Draft.safeParse(Object.fromEntries(formData));
  if (!parsed.success) {
    return {
      status: "error",
      message: translator(await readLocale())("chat.refused"),
    };
  }
  const { org, to, body, repliedTo } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/chat/messages`,
      z.unknown(),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          to,
          body,
          ...(repliedTo ? { repliedTo } : {}),
        } satisfies Schemas["ChatDraft"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/chat`, "layout");
  return { status: "done" };
}

/**
 * Marks a conversation read up to `upTo`, the last message the page
 * showed, so a message that arrived since stays unread. A mark that is
 * refused leaves the count as it was, and the page says nothing:
 * nothing the reader wrote is lost by it.
 */
export async function markChatRead(
  org: string,
  withGrn: string,
  upTo: string,
): Promise<void> {
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/chat/read?with=${encodeURIComponent(withGrn)}&upTo=${encodeURIComponent(upTo)}`,
      z.unknown(),
      { method: "POST" },
    );
  } catch {
    return;
  }
  revalidatePath(`/console/orgs/${org}/chat`, "layout");
}
