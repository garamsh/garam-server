import { z } from "zod";

import { GaramApiError, garamFetch, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import type { SignInKind } from "../kinds";
import { signInHeaders } from "./sign-in-request";

/**
 * A sign-in somebody proved at a provider that waits for what they decide
 * (garam ADR-0462 decision 9).
 */
export type HeldSignIn = components["schemas"]["HeldSignIn"];

const HeldParser = parserFor<HeldSignIn>()(
  z.object({
    kind: z.enum(["google", "apple"]),
    nickname: z.string().optional(),
    add: z.boolean(),
    // Any string is a kind: one added later has a general name.
    accounts: z.array(z.custom<SignInKind>((kind) => typeof kind === "string")),
    next: z.string(),
    expiresAt: z.string(),
  }),
);

/** The sign-in held for this browser, or null where none is. */
export async function lookupHeldSignIn(): Promise<HeldSignIn | null> {
  try {
    return await garamFetch("/auth/held", HeldParser, {
      headers: await signInHeaders(),
    });
  } catch (error) {
    if (error instanceof GaramApiError && error.status === 404) return null;
    throw error;
  }
}
