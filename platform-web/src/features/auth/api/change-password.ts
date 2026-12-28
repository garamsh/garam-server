"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import {
  GaramApiError,
  garamFetch,
  garamFetchAuthenticated,
  isUnauthenticated,
  refusal,
} from "@/lib/garam";

import { refusedForShown } from "./shown-account";

/** What the password form shows: nothing yet, done, or why not. */
export type ChangePasswordState =
  | { status: "idle" }
  | { status: "changed" }
  | { status: "refused"; why: "wrong" | "length" | "none" | "tooMany" }
  | { status: "error"; message: string };

const Schema = z.object({
  currentPassword: z.string().min(1),
  newPassword: z.string().min(1),
});

const REFUSALS = { 400: "length", 409: "none", 429: "tooMany" } as const;

/**
 * Changes the signed-in person's password, which ends their other
 * sessions (ADR-0378), where the browser is still signed in to the
 * account the form says its screen was drawn for. Neither password is put in the state answered.
 */
export async function changePassword(
  _state: ChangePasswordState,
  formData: FormData,
): Promise<ChangePasswordState> {
  const parsed = Schema.safeParse({
    currentPassword: formData.get("currentPassword"),
    newPassword: formData.get("newPassword"),
  });
  if (!parsed.success) return { status: "refused", why: "length" };
  const refused = await refusedForShown(formData.get("shown"));
  if (refused !== null) return { status: "error", message: refused };
  try {
    await garamFetch("/me/password", z.unknown(), {
      method: "PUT",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(parsed.data),
    });
  } catch (error) {
    // A wrong current password and a lapsed session are both 401. Only
    // the second fails this read, which then sends the person to sign in.
    if (isUnauthenticated(error)) {
      await garamFetchAuthenticated("/me", z.unknown());
      return { status: "refused", why: "wrong" };
    }
    if (error instanceof GaramApiError && error.status in REFUSALS) {
      return {
        status: "refused",
        why: REFUSALS[error.status as keyof typeof REFUSALS],
      };
    }
    return refusal(error);
  }
  revalidatePath("/console/settings/profile");
  return { status: "changed" };
}
