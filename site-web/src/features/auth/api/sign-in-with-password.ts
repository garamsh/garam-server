"use server";

import { z } from "zod";

import { GaramApiError, garamRequest, refusal } from "@/lib/garam";
import { PASSWORD_REFUSED } from "@garam/platform-sdk-ts/password-credentials";
import {
  DEFAULT_RETURN_PATH,
  RETURN_PARAM,
  safeLandingPath,
} from "@garam/platform-sdk-ts/return-path";
import type { components } from "@garam/platform-sdk-ts/api";

import { readLocale } from "@/lib/locale-server";

import { FORM_INCOMPLETE, refusalIn } from "../refusal-words";
import { AUTH_WORDS } from "../words";
import { keepSignIn, signInHeaders } from "./sign-in-request";

/** What the sign-in form has to show: nothing yet, or a refusal. */
export type SignInWithPasswordState =
  | { status: "idle" }
  | { status: "error"; message: string }
  // Signed in: the form takes the visitor to `to` itself.
  | { status: "redirect"; to: string };

// Neither field is bounded here. What a username may look like is
// registration's rule, and holding it at sign-in would answer a
// mis-shaped username differently from a wrong password — the
// distinction ADR-0041 exists to keep out of the answer.
const Schema = z.object({ username: z.string(), password: z.string() });

/**
 * Signs in with a username or an address and a password, and lands where the form
 * says — the issuer's authorization request it continues to, or a
 * console path (garam ADR-0340) — or on the console.
 * The password travels in this request's body and nowhere else: no
 * path, no query, and no field of the state this returns.
 */
export async function signInWithPassword(
  state: SignInWithPasswordState,
  formData: FormData,
): Promise<SignInWithPasswordState> {
  const next = await signIn(state, formData);
  // A refusal is said in the language the page is served in (ADR-0361).
  return next.status === "error"
    ? { ...next, message: refusalIn(await readLocale(), next.message) }
    : next;
}

async function signIn(
  _state: SignInWithPasswordState,
  formData: FormData,
): Promise<SignInWithPasswordState> {
  const parsed = Schema.safeParse({
    username: formData.get("username"),
    password: formData.get("password"),
  });
  if (!parsed.success) {
    return { status: "error", message: FORM_INCOMPLETE };
  }

  try {
    const response = await garamRequest("/auth/password/login", {
      method: "POST",
      headers: await signInHeaders(),
      body: JSON.stringify(
        parsed.data satisfies components["schemas"]["PasswordLogin"],
      ),
    });
    await keepSignIn(response);
  } catch (error) {
    // A refused credential renders the console's own sentence, so the
    // one answer the interface gives rests on nothing it cannot check.
    // Every other refusal reads as `refusal` writes it: the bound of
    // ADR-0041 answers 429 here, and reporting that as a wrong password
    // would blame a person for the load. An unreachable API is a state
    // the form renders, not a throw: the boundary would replace the
    // form and lose what was typed into it.
    if (error instanceof GaramApiError && error.status === 401) {
      // Which of the two was typed is the person's own word, so naming it
      // tells nothing of whether an account holds it.
      return {
        status: "error",
        message: parsed.data.username.includes("@")
          ? AUTH_WORDS.en.emailPasswordRefused
          : PASSWORD_REFUSED,
      };
    }
    return refusal(error);
  }

  // Not `redirect()`: the server renders a same-host redirect target as
  // a page, and the issuer's authorization request is an endpoint that
  // answers with a redirect to the console, so the form navigates.
  return {
    status: "redirect",
    to: safeLandingPath(formData.get(RETURN_PARAM)) ?? DEFAULT_RETURN_PATH,
  };
}
