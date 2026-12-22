"use server";

import { z } from "zod";

import { lookupChatMessages } from "@/features/orgs";

const Conversation = z.object({
  org: z.string().min(1),
  withGrn: z.string().min(1),
});

/**
 * The newest message of a conversation, empty where nothing is said yet,
 * or null where it was not answered, so what is on screen stays.
 */
export async function newestMessage(
  org: string,
  withGrn: string,
): Promise<string | null> {
  const asked = Conversation.safeParse({ org, withGrn });
  if (!asked.success) return null;
  const read = await lookupChatMessages(asked.data.org, asked.data.withGrn);
  return read.status === "ok" ? (read.data.messages.at(-1)?.id ?? "") : null;
}
