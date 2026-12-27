"use server";

import { z } from "zod";

import {
  GaramApiError,
  garamFetch,
  garamRequest,
  parserFor,
  refusal,
} from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import type { components } from "@garam/platform-sdk-ts/api";
import { parsePassword } from "@garam/platform-sdk-ts/password-credentials";
import {
  DEFAULT_RETURN_PATH,
  safeLandingPath,
} from "@garam/platform-sdk-ts/return-path";

import { isAddress } from "../address";
import type { SignInKind } from "../kinds";
import { FORM_INCOMPLETE, refusalIn } from "../refusal-words";
import { AUTH_WORDS } from "../words";
import { keepSignIn, signInHeaders } from "./sign-in-request";

/** A field of the forms a refusal can be about. */
export type EmailField = "nickname" | "email" | "code" | "password";

type Refused = { status: "error"; message: string; field?: EmailField };

const NICKNAME_MAX_LENGTH = 100;

const CodeSent = parserFor<components["schemas"]["EmailCodeSent"]>()(
  z.object({ flow: z.string(), expiresAt: z.string() }),
);

/**
 * Has garam mail a code to `email` and answers the `flow` it is good
 * with. Whether the address has an account is not in the answer
 * (garam ADR-0421 decision 6).
 */
export async function requestEmailCode(
  email: string,
): Promise<{ status: "sent"; flow: string } | Refused> {
  const words = AUTH_WORDS[await readLocale()];
  const address = z.string().safeParse(email);
  if (!address.success || !isAddress(address.data)) {
    return { status: "error", message: words.emailRefused, field: "email" };
  }
  try {
    const { flow } = await garamFetch("/auth/email/code", CodeSent, {
      method: "POST",
      headers: await signInHeaders(),
      body: JSON.stringify({
        email: address.data,
      } satisfies components["schemas"]["EmailCodeRequest"]),
    });
    return { status: "sent", flow };
  } catch (error) {
    if (error instanceof GaramApiError && error.status === 400) {
      return { status: "error", message: words.emailRefused, field: "email" };
    }
    return refusedIn(words, error);
  }
}

const Verification = z.object({
  email: z.string(),
  flow: z.string(),
  code: z.string(),
  password: z.string(),
  // Absent, the password of the account there is is replaced.
  nickname: z.string().optional(),
  ageConfirmed: z.boolean(),
  // The person was told that a Google or Apple account has the address.
  separate: z.boolean().optional(),
  next: z.string().nullable(),
});

/** What the second step of the forms sends. */
export type EmailCodeVerification = z.infer<typeof Verification>;

/**
 * Spends a code: with a `nickname` it makes the account of the address,
 * and without one it replaces the password of the one there is. Either
 * signs in and lands on `next`. `account_exists` and `account_absent` say
 * that the code is right and nothing has changed, so the form asks the
 * person and sends it again the other way. `account_elsewhere` says so of
 * an address that only accounts signed in to another way have, and which
 * ways those are (garam ADR-0462 decision 12).
 *
 * What the request says by itself is refused here, since a refusal of
 * the api's would come without the field it is about.
 */
export async function verifyEmailCode(
  verification: EmailCodeVerification,
): Promise<
  | { status: "redirect"; to: string }
  | { status: "account_exists" }
  | { status: "account_absent" }
  | { status: "account_elsewhere"; accounts: SignInKind[] }
  | Refused
> {
  const locale = await readLocale();
  const words = AUTH_WORDS[locale];
  const parsed = Verification.safeParse(verification);
  if (!parsed.success) {
    return { status: "error", message: refusalIn(locale, FORM_INCOMPLETE) };
  }
  const { email, flow, ageConfirmed, separate, next } = parsed.data;
  const nickname = parsed.data.nickname?.trim();
  if (
    nickname !== undefined &&
    (nickname === "" || [...nickname].length > NICKNAME_MAX_LENGTH)
  ) {
    return {
      status: "error",
      message: words.nicknameRefused,
      field: "nickname",
    };
  }
  const code = parsed.data.code.replace(/\s/gu, "");
  if (!/^[0-9]{8}$/u.test(code)) {
    return { status: "error", message: words.codeIncomplete, field: "code" };
  }
  const password = parsePassword(parsed.data.password);
  if (password.status === "error") {
    return {
      status: "error",
      message: refusalIn(locale, password.message),
      field: "password",
    };
  }

  try {
    const response = await garamRequest("/auth/email/verify", {
      method: "POST",
      headers: await signInHeaders(),
      body: JSON.stringify({
        email,
        flow,
        code,
        password: password.value,
        ...(nickname === undefined ? {} : { nickname, ageConfirmed, separate }),
      } satisfies components["schemas"]["EmailCodeVerification"]),
    });
    await keepSignIn(response);
  } catch (error) {
    const reason =
      error instanceof GaramApiError ? error.reason?.code : undefined;
    if (reason === "account_exists" || reason === "account_absent") {
      return { status: reason };
    }
    if (reason === "account_elsewhere") {
      const accounts =
        (error instanceof GaramApiError ? error.reason?.accounts : null) ?? [];
      return { status: reason, accounts };
    }
    if (reason === "code_rejected") {
      return { status: "error", message: words.codeRejected, field: "code" };
    }
    return refusedIn(words, error, "verifyEmailCode");
  }
  return {
    status: "redirect",
    to: safeLandingPath(next) ?? DEFAULT_RETURN_PATH,
  };
}

/** A refusal about the form as a whole, in the page's language. */
async function refusedIn(
  words: (typeof AUTH_WORDS)["en" | "ko"],
  error: unknown,
  operation: "requestEmailCode" | "verifyEmailCode" = "requestEmailCode",
): Promise<Refused> {
  if (error instanceof GaramApiError) {
    if (error.status === 429) {
      return { status: "error", message: words.tooManyCodes };
    }
    if (error.reason?.code === "mail_suppressed") {
      return { status: "error", message: words.mailSuppressed, field: "email" };
    }
    if (error.reason?.code === "name.unseen") {
      return { status: "error", message: words.nameUnseen, field: "nickname" };
    }
    if (error.reason?.code === "account_erasing") {
      return { status: "error", message: words.accountErasing };
    }
  }
  const { message } = refusal(error, operation);
  return { status: "error", message: refusalIn(await readLocale(), message) };
}
