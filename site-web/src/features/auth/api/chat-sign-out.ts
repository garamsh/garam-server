import "server-only";

import { z } from "zod";

import { garamFetch } from "@/lib/garam";

/** How long a sign-out waits to hear where the chat's origin is. */
const WAIT_MS = 3000;

// A 204 carries no body: there is no chat to reach.
const answer = z.object({ address: z.url() }).optional();

/**
 * Where a browser goes once it is signed out, so that the chat's origin
 * deletes what it keeps (garam-server ADR-0460 decision 6). It is asked
 * before the session ends. Whatever fails, there is no address: a
 * sign-out waits on nothing of the chat's.
 */
export async function chatSignOutAddress(
  headers: HeadersInit,
): Promise<string | undefined> {
  try {
    const made = await garamFetch("/auth/chat-sign-out", answer, {
      method: "POST",
      headers,
      signal: AbortSignal.timeout(WAIT_MS),
    });
    return made?.address;
  } catch (error) {
    // The error's kind alone: a body it could not read may hold the value.
    console.error(
      "asking for the chat's sign-out failed:",
      error instanceof Error ? error.name : typeof error,
    );
    return undefined;
  }
}
