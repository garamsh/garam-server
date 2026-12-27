"use server";

// Next.js exports no public test for the throws of `redirect()` and
// `notFound()`; these are the modules they build them from.
import { isRedirectError } from "next/dist/client/components/redirect-error";
import { z } from "zod";

import { lookupChatMessages } from "@/features/orgs";
import { logReadFailure } from "@/lib/log-read-failure";
import type { Said } from "@garam/design/chat/made.ts";

const Asked = z.object({
  org: z.string().min(1),
  withGrn: z.string().min(1),
  token: z.string(),
});

/** A page of a conversation, as the panel reads what was made from it. */
export type Earlier =
  | {
      status: "ok";
      /** `requestId` is on a message the reader sent with one. */
      said: (Said & { requestId?: string })[];
      next: string;
    }
  | { status: "failed" };

/**
 * Reads the latest page of a conversation, or with `token` the older one
 * it names. A failure is answered and not thrown, so the panel stays; the
 * one throw let through is the redirect to sign-in.
 */
export async function earlierMessages(
  org: string,
  withGrn: string,
  token: string,
): Promise<Earlier> {
  const asked = Asked.safeParse({ org, withGrn, token });
  if (!asked.success) return { status: "failed" };
  try {
    const read = await lookupChatMessages(
      asked.data.org,
      asked.data.withGrn,
      asked.data.token || undefined,
    );
    if (read.status !== "ok") return { status: "failed" };
    return {
      status: "ok",
      said: read.data.messages.map(
        ({ id, sender, sentAt, body, requestId }) => ({
          id,
          sender,
          sentAt,
          text: body,
          ...(requestId ? { requestId } : {}),
        }),
      ),
      next: read.data.nextPageToken ?? "",
    };
  } catch (error) {
    if (isRedirectError(error)) throw error;
    logReadFailure(error);
    return { status: "failed" };
  }
}
