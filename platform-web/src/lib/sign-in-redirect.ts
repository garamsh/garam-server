import "server-only";

import { headers } from "next/headers";
import { redirect } from "next/navigation";

import {
  RETURN_PATH_HEADER,
  safeReturnPath,
  withReturnPath,
} from "@garam/platform-sdk-ts/return-path";

import { SIGN_IN_PATH } from "@/lib/sign-in-path";

/**
 * Sends a visitor whose session the backend rejected to sign in again,
 * as the issuer's web client (garam ADR-0340), carrying the console
 * path the request was for, so an invitation opened with an expired
 * cookie keeps its token through the sign-in that follows. The
 * callback replaces the cookie the backend rejected.
 */
export async function redirectToSignIn(): Promise<never> {
  const path = safeReturnPath((await headers()).get(RETURN_PATH_HEADER));
  redirect(withReturnPath(SIGN_IN_PATH, path));
}
