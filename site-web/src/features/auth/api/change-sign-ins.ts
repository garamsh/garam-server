"use server";

import { z } from "zod";

import { GaramApiError, garamRequest, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import type { components } from "@garam/platform-sdk-ts/api";
import { parsePassword } from "@garam/platform-sdk-ts/password-credentials";

import { isKnown, type SignInKind } from "../kinds";
import { FORM_INCOMPLETE, refusalIn } from "../refusal-words";
import { AUTH_WORDS } from "../words";
import type { EmailField } from "./email-code";
import { keepBrowserCookies, signedInHeaders } from "./sign-in-request";

/** The refusals of a change the page has a screen of its own for. */
const TOLD = [
  "sign_in_again",
  "way_elsewhere",
  "way_exists",
  "last_way",
  "sign_in_other_way",
  "way_added_recently",
] as const;

/** What came of adding a way or taking one off. */
export type ChangeOutcome =
  | { status: "done" }
  | { status: (typeof TOLD)[number] }
  // The proof or the way is not there any longer.
  | { status: "gone" }
  | { status: "error"; message: string; field?: EmailField };

/** Adds the sign-in held for this browser to the signed-in account. */
export async function addHeldSignIn(): Promise<ChangeOutcome> {
  return change("/me/sign-ins", "POST", { held: true });
}

const Addition = z.object({
  email: z.string(),
  flow: z.string(),
  code: z.string(),
  // Absent where the account keeps the password it has.
  password: z.string().optional(),
});

/** What the second step of adding an address sends. */
export type EmailAddition = z.infer<typeof Addition>;

/** Adds an address by the code mailed to it. */
export async function addEmailSignIn(
  addition: EmailAddition,
): Promise<ChangeOutcome> {
  const locale = await readLocale();
  const parsed = Addition.safeParse(addition);
  if (!parsed.success) {
    return { status: "error", message: refusalIn(locale, FORM_INCOMPLETE) };
  }
  const { email, flow } = parsed.data;
  const code = parsed.data.code.replace(/\s/gu, "");
  if (!/^[0-9]{8}$/u.test(code)) {
    return {
      status: "error",
      message: AUTH_WORDS[locale].codeIncomplete,
      field: "code",
    };
  }
  if (parsed.data.password === undefined) {
    return change("/me/sign-ins", "POST", { email: { email, flow, code } });
  }
  const password = parsePassword(parsed.data.password);
  if (password.status === "error") {
    return {
      status: "error",
      message: refusalIn(locale, password.message),
      field: "password",
    };
  }
  return change("/me/sign-ins", "POST", {
    email: { email, flow, code, password: password.value },
  });
}

/** Takes the way of `kind` off the signed-in account. */
export async function removeSignIn(kind: SignInKind): Promise<ChangeOutcome> {
  if (!isKnown(kind)) return { status: "gone" };
  return change(`/me/sign-ins/${kind}`, "DELETE");
}

async function change(
  path: string,
  method: "POST" | "DELETE",
  body?: components["schemas"]["SignInAddition"],
): Promise<ChangeOutcome> {
  const locale = await readLocale();
  const words = AUTH_WORDS[locale];
  try {
    await keepBrowserCookies(
      await garamRequest(path, {
        method,
        headers: await signedInHeaders(),
        ...(body && { body: JSON.stringify(body) }),
      }),
    );
    return { status: "done" };
  } catch (error) {
    if (error instanceof GaramApiError) {
      const reason = error.reason?.code;
      if (reason === "code_rejected") {
        return { status: "error", message: words.codeRejected, field: "code" };
      }
      const told = TOLD.find((known) => known === reason);
      if (told !== undefined) return { status: told };
      // No session is there: signing in is what it takes as well.
      if (error.status === 401) return { status: "sign_in_again" };
      if (error.status === 404) return { status: "gone" };
      if (error.status === 429) {
        return { status: "error", message: words.tooManyCodes };
      }
    }
    const { message } = refusal(error);
    return { status: "error", message: refusalIn(locale, message) };
  }
}
