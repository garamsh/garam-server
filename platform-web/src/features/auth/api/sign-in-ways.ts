import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

/** What a way to sign in is (garam ADR-0462). */
export type SignInKind = components["schemas"]["SignInKind"];

/** Any string is a kind: one added later has a general name. */
export const SignInKindParser = z.custom<SignInKind>(
  (kind) => typeof kind === "string",
);

const WaysParser = parserFor<components["schemas"]["SignInWays"]>()(
  z.object({
    ways: z.array(
      z.object({
        kind: SignInKindParser,
        addedAt: z.string(),
        current: z.boolean(),
      }),
    ),
    address: z.string().optional(),
  }),
);

/** A way to sign in, and when it was added. */
export type SignInWay = { kind: SignInKind; addedAt: string };

/**
 * The ways the signed-in person signs in, the oldest first, or null where
 * garam did not answer, or is of a version that lists none: the webs are
 * deployed before the api.
 */
export async function listMySignIns(): Promise<SignInWay[] | null> {
  try {
    const { ways } = await garamFetchAuthenticated("/me/sign-ins", WaysParser);
    return ways;
  } catch (error) {
    if (
      error instanceof GaramUnreachableError ||
      (error instanceof GaramApiError && error.status === 404)
    ) {
      return null;
    }
    throw error;
  }
}

/**
 * The address the signed-in person signed in with, which garam holds for
 * ten minutes of this browser; null past them, and where garam did not
 * answer. A form fills it in and never needs it.
 */
export async function lookupSignInAddress(): Promise<string | null> {
  try {
    const { address } = await garamFetchAuthenticated(
      "/me/sign-ins",
      WaysParser,
    );
    return address ?? null;
  } catch (error) {
    if (
      error instanceof GaramUnreachableError ||
      error instanceof GaramApiError
    ) {
      return null;
    }
    throw error;
  }
}
