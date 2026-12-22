"use server";

import { z } from "zod";

import { settle } from "../../../../_components/read-chats";
import { lookupChatMessages } from "@/features/orgs";

const Conversation = z.object({
  org: z.string().min(1),
  withGrn: z.string().min(1),
});

/**
 * How long the platform has to answer. Next.js runs Server Actions one
 * after another, so a send waits behind this one.
 */
const PATIENCE_MS = 5_000;

/**
 * The newest message of a conversation, empty where nothing is said yet,
 * or null where it was not answered, so what is on screen stays. The one
 * throw let through is the redirect to sign-in.
 */
export async function newestMessage(
  org: string,
  withGrn: string,
): Promise<string | null> {
  const asked = Conversation.safeParse({ org, withGrn });
  if (!asked.success) return null;
  const read = await settle(
    lookupChatMessages(
      asked.data.org,
      asked.data.withGrn,
      undefined,
      AbortSignal.timeout(PATIENCE_MS),
    ),
  );
  return read?.status === "ok" ? (read.data.messages.at(-1)?.id ?? "") : null;
}
