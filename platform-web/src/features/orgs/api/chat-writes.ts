"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  refusal,
} from "@/lib/garam";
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
  requestId: z.string().optional(),
});

/** A send's answer; `unanswered` where the message may have been kept. */
export type ChatPostState = RegistrationState | { status: "unanswered" };

// A dropped connection and a proxy that gave up say nothing of whether
// garam kept the message.
const isUnanswered = (error: unknown) =>
  error instanceof GaramUnreachableError ||
  (error instanceof GaramApiError && [502, 503, 504].includes(error.status));

/** Says something to a member, a bot or a group. */
export async function postChatMessage(
  _state: ChatPostState,
  formData: FormData,
): Promise<ChatPostState> {
  const parsed = Draft.safeParse(Object.fromEntries(formData));
  if (!parsed.success) {
    return {
      status: "error",
      message: translator(await readLocale())("chat.refused"),
    };
  }
  const { org, to, body, repliedTo, requestId } = parsed.data;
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
          ...(requestId ? { requestId } : {}),
        } satisfies Schemas["ChatDraft"]),
      },
    );
  } catch (error) {
    if (isUnanswered(error)) return { status: "unanswered" };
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

const OneChat = z.object({
  org: z.string().min(1),
  with: z.string().min(1),
});

/**
 * Names or archives one of the caller's chats; a field left out stays,
 * and an empty name takes the name away.
 */
export async function setChatSettings(
  chat: { org: string; with: string },
  settings: Schemas["ChatSettings"],
): Promise<RegistrationState> {
  const parsed = OneChat.safeParse(chat);
  if (!parsed.success) return refusedChat();
  const { org } = parsed.data;
  try {
    await garamFetchAuthenticated(
      chatPath(org, "settings", chat.with),
      z.unknown(),
      {
        method: "PATCH",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(settings),
      },
    );
  } catch (error) {
    if (
      error instanceof GaramApiError &&
      error.reason?.code === "name.unseen"
    ) {
      const t = translator(await readLocale());
      return { status: "error", message: t("chat.nameUnseen") };
    }
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/chat`, "layout");
  return { status: "done" };
}

/**
 * Deletes the caller's chat with a bot for good. One that is not there
 * is deleted already, as when the answer to an earlier try was lost.
 */
export async function deleteChat(chat: {
  org: string;
  with: string;
}): Promise<RegistrationState> {
  const parsed = OneChat.safeParse(chat);
  if (!parsed.success) return refusedChat();
  const { org } = parsed.data;
  try {
    await garamFetchAuthenticated(chatPath(org, "", chat.with), z.unknown(), {
      method: "DELETE",
    });
  } catch (error) {
    const gone =
      error instanceof GaramApiError &&
      error.reason?.code === "message.chat_not_found";
    if (!gone) return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/chat`, "layout");
  return { status: "done" };
}

async function refusedChat(): Promise<RegistrationState> {
  return {
    status: "error",
    message: translator(await readLocale())("chat.refused"),
  };
}

function chatPath(org: string, leaf: "" | "settings", withGrn: string) {
  return `/orgs/${encodeURIComponent(org)}/chat${leaf && "/"}${leaf}?with=${encodeURIComponent(withGrn)}`;
}
