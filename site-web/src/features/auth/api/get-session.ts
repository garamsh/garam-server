import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetch,
  isUnauthenticated,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

/** The signed-in user, as the backend describes one. */
export type User = components["schemas"]["User"];

// Tied to the type `platform/api/openapi.yaml` generated, in both
// directions: a field the specification adds, drops or retypes fails
// the typecheck here rather than reaching the shell as a cast, and a
// field only the parser demands fails it rather than refusing a valid
// response as a contract violation.
const UserParser = parserFor<User>()(
  z.object({
    grn: z.string(),
    nickname: z.string(),
    hasPassword: z.boolean().optional(),
  }),
);

/** The deletion of the account, as the backend describes one. */
export type AccountDeletion = components["schemas"]["AccountDeletion"];

const DeletionParser = parserFor<AccountDeletion>()(
  z.object({
    nickname: z.string(),
    dueAt: z.string().optional(),
    handOver: z.array(z.object({ slug: z.string(), name: z.string() })),
    connections: z.number(),
  }),
);

/**
 * What the backend was able to say about the caller's session. `closing`
 * is the session of an account being deleted, which reaches its deletion
 * and signing out alone (garam ADR-0420). An API
 * that never answered is its own answer: a caller that collapsed it into
 * "signed out" would send a visitor to a login page that cannot work.
 */
export type SessionState =
  | { status: "signed-in"; user: User }
  | { status: "closing"; deletion: AccountDeletion }
  | { status: "signed-out" }
  | { status: "unreachable" };

/**
 * Asks the backend who the caller is. The backend's `/me` is the only
 * source of session truth; the cookie alone proves nothing (it may be
 * expired or revoked).
 */
export async function getSession(): Promise<SessionState> {
  try {
    return await readSession();
  } catch (error) {
    if (isUnauthenticated(error)) {
      return { status: "signed-out" };
    }
    if (error instanceof GaramUnreachableError) {
      return { status: "unreachable" };
    }
    throw error;
  }
}

async function readSession(): Promise<SessionState> {
  try {
    return { status: "signed-in", user: await garamFetch("/me", UserParser) };
  } catch (error) {
    if (
      error instanceof GaramApiError &&
      error.reason?.code === "account_closing"
    ) {
      return {
        status: "closing",
        deletion: await garamFetch("/me/deletion", DeletionParser),
      };
    }
    throw error;
  }
}
