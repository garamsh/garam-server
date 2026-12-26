"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";
import { signInAgainPath } from "@/lib/sign-in-path";
import { siteUrl } from "@/lib/site-url";
import { clearSessionCookie } from "@garam/platform-sdk-ts/session-cookie";

import { DELETE_ACCOUNT_PATH } from "../delete-account-path";

/** What the dialog shows: nothing yet, or why the account stands. */
export type DeleteAccountState =
  | { status: "idle" }
  // The person became the one owner of an organization: the page, read
  // again, names it.
  | { status: "held" }
  | { status: "error"; message: string };

/**
 * Asks for the signed-in person's account to be deleted (garam
 * ADR-0420), which ends every sign-in, this one included, and lands on
 * the site's sign-in. The backend takes only a sign-in of the last ten
 * minutes: an older one is sent to sign in and back to the dialog.
 */
export async function deleteAccount(): Promise<DeleteAccountState> {
  try {
    await garamFetchAuthenticated("/me/deletion", z.unknown(), {
      method: "PUT",
    });
  } catch (error) {
    const reason =
      error instanceof GaramApiError ? error.reason?.code : undefined;
    if (reason === "sign_in_again") {
      redirect(signInAgainPath(DELETE_ACCOUNT_PATH));
    }
    if (reason === "last_owner") {
      revalidatePath("/console/settings/profile");
      return { status: "held" };
    }
    return refusal(error);
  }
  await clearSessionCookie();
  redirect(siteUrl("/login"));
}
