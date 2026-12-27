import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

/** What deleting the person's account does (garam ADR-0420). */
export type AccountDeletion = components["schemas"]["AccountDeletion"];

const AccountDeletionParser = parserFor<AccountDeletion>()(
  z.object({
    offered: z.boolean().default(false),
    nickname: z.string(),
    dueAt: z.string().optional(),
    handOver: z.array(z.object({ slug: z.string(), name: z.string() })),
    connections: z.number(),
    appleByHand: z.boolean().optional(),
  }),
);

/**
 * What stands in the way of deleting the signed-in person's account and
 * what it ends, or null where garam did not answer, or is of a version
 * that deletes no account: the webs are deployed before the api.
 */
export async function lookupMyDeletion(): Promise<AccountDeletion | null> {
  try {
    return await garamFetchAuthenticated("/me/deletion", AccountDeletionParser);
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
