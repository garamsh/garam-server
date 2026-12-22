"use server";

// Next.js exports no public test for the throws of `redirect()` and
// `notFound()`; these are the modules they build them from.
import { isHTTPAccessFallbackError } from "next/dist/client/components/http-access-fallback/http-access-fallback";
import { isRedirectError } from "next/dist/client/components/redirect-error";
import { z } from "zod";

import { lookupChatMessages } from "@/features/orgs";
import { logReadFailure } from "@/lib/log-read-failure";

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
 * What a conversation holds last: its newest message, empty where
 * nothing is said yet; `gone` where the caller may read it no more or it
 * is not there; or `unanswered`, which tells nothing of it.
 */
export type Newest =
  { status: "ok"; id: string } | { status: "gone" } | { status: "unanswered" };

/**
 * Reads the newest message of a conversation. A failure is answered and
 * not thrown, so what is on screen stays; the one throw let through is
 * the redirect to sign-in.
 */
export async function newestMessage(
  org: string,
  withGrn: string,
): Promise<Newest> {
  const asked = Conversation.safeParse({ org, withGrn });
  if (!asked.success) return { status: "unanswered" };
  try {
    const read = await lookupChatMessages(
      asked.data.org,
      asked.data.withGrn,
      undefined,
      AbortSignal.timeout(PATIENCE_MS),
    );
    if (read.status === "ok") {
      return { status: "ok", id: read.data.messages.at(-1)?.id ?? "" };
    }
    return { status: read.status === "forbidden" ? "gone" : "unanswered" };
  } catch (error) {
    if (isRedirectError(error)) throw error;
    if (isHTTPAccessFallbackError(error)) return { status: "gone" };
    logReadFailure(error);
    return { status: "unanswered" };
  }
}
