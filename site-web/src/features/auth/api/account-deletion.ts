"use server";

import { redirect } from "next/navigation";
import { z } from "zod";

import {
  GaramApiError,
  garamFetch,
  garamRequest,
  isUnauthenticated,
  refusal,
} from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import {
  signInTargetOf,
  targetOfLanding,
  withSignInTarget,
} from "@/lib/sign-in-target";
import {
  DEFAULT_RETURN_PATH,
  RETURN_PARAM,
  safeLandingPath,
} from "@garam/platform-sdk-ts/return-path";
import { clearSessionCookie } from "@garam/platform-sdk-ts/session-cookie";

import { refusalIn } from "../refusal-words";
import { SCRIPTED_PARAM } from "../scripted-param";
import { chatSignOutAddress } from "./chat-sign-out";
import { keepBrowserCookies, signedInHeaders } from "./sign-in-request";

/** What the screen of an account being deleted has to show. */
export type KeepAccountState =
  | { status: "idle" }
  | { status: "error"; message: string }
  // Erasing has begun, and nothing takes it back.
  | { status: "erasing" }
  // Kept: the form takes the person to `to` itself.
  | { status: "redirect"; to: string };

/**
 * Takes back the deletion of the account this session is of (garam
 * ADR-0420), and lands where the sign-in was going.
 */
export async function keepAccount(
  _state: KeepAccountState,
  formData: FormData,
): Promise<KeepAccountState> {
  const to = safeLandingPath(formData.get(RETURN_PARAM)) ?? DEFAULT_RETURN_PATH;
  try {
    await garamFetch("/me/deletion", z.unknown(), { method: "DELETE" });
  } catch (error) {
    if (
      error instanceof GaramApiError &&
      error.reason?.code === "account_erasing"
    ) {
      return { status: "erasing" };
    }
    // The session ended meanwhile: the way in is where it lands.
    if (isUnauthenticated(error)) return { status: "redirect", to };
    const refused = refusal(error);
    return {
      ...refused,
      message: refusalIn(await readLocale(), refused.message),
    };
  }
  return { status: "redirect", to };
}

/**
 * Signs out of an account being deleted and shows the ways in, for the
 * same place the sign-in was going. The cookie goes with the attempt,
 * whether or not the backend could end the session.
 */
export async function signOutOfClosing(formData: FormData): Promise<void> {
  // A form posted before the page's script runs may be sent on only
  // where the page's `form-action` names, which the chat's origin is
  // not.
  const chat = formData.has(SCRIPTED_PARAM)
    ? await chatSignOutAddress(await signedInHeaders())
    : undefined;
  try {
    await keepBrowserCookies(
      await garamRequest("/auth/logout", {
        method: "POST",
        headers: await signedInHeaders(),
      }),
    );
  } catch (error) {
    if (!isUnauthenticated(error)) throw error;
  } finally {
    await clearSessionCookie();
  }
  if (chat) redirect(chat);
  const landing = formData.get(RETURN_PARAM);
  redirect(
    withSignInTarget(
      "/login",
      typeof landing === "string"
        ? targetOfLanding(landing)
        : signInTargetOf({}),
    ),
  );
}
