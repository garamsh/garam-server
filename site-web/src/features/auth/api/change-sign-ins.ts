"use server";

import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamRequest,
  refusal,
} from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import type { components } from "@garam/platform-sdk-ts/api";
import { parsePassword } from "@garam/platform-sdk-ts/password-credentials";

import { isKnown, type ProviderKind, type SignInKind } from "../kinds";
import { FORM_INCOMPLETE, refusalIn } from "../refusal-words";
import { AUTH_WORDS } from "../words";
import type { EmailField } from "./email-code";
import { getSession } from "./get-session";
import { lookupHeldSignIn } from "./held-sign-in";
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
  // The browser is signed in to another account than the page showed.
  | { status: "account_changed" }
  // The proof or the way is not there any longer.
  | { status: "gone" }
  // The proof is good, and not for this account.
  | { status: "not_this_account" }
  | { status: "error"; message: string; field?: EmailField };

/** The held sign-in a page asked about. */
export type HeldAsked = { kind: ProviderKind; expiresAt: string };

/**
 * Adds the sign-in held for this browser to `account`. Each change here
 * takes the account its page showed, by its GRN, and changes no other: the
 * browser may have signed in to another since, in another tab. What is
 * held may have been replaced the same way, so `asked` names it.
 */
export async function addHeldSignIn(
  account: string,
  asked: HeldAsked,
): Promise<ChangeOutcome> {
  return changing(account, async () => {
    const held = await lookupHeldSignIn();
    if (held?.kind !== asked.kind || held.expiresAt !== asked.expiresAt) {
      return { status: "gone" };
    }
    const outcome = await change("/me/sign-ins", "POST", { held: true });
    // One no account was named for goes to those that have its address.
    return outcome.status === "gone" && !held.add
      ? { status: "not_this_account" }
      : outcome;
  });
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

/** Adds an address to `account` by the code mailed to it. */
export async function addEmailSignIn(
  account: string,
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
    return changing(account, () =>
      change("/me/sign-ins", "POST", { email: { email, flow, code } }),
    );
  }
  const password = parsePassword(parsed.data.password);
  if (password.status === "error") {
    return {
      status: "error",
      message: refusalIn(locale, password.message),
      field: "password",
    };
  }
  return changing(account, () =>
    change("/me/sign-ins", "POST", {
      email: { email, flow, code, password: password.value },
    }),
  );
}

/** Takes the way of `kind` off `account`. */
export async function removeSignIn(
  account: string,
  kind: SignInKind,
): Promise<ChangeOutcome> {
  if (!isKnown(kind)) return { status: "gone" };
  return changing(account, () => change(`/me/sign-ins/${kind}`, "DELETE"));
}

/** Runs `act` where the browser is signed in to `account`. */
async function changing(
  account: string,
  act: () => Promise<ChangeOutcome>,
): Promise<ChangeOutcome> {
  try {
    const session = await getSession();
    if (session.status === "unreachable") throw new GaramUnreachableError();
    if (session.status !== "signed-in") return { status: "sign_in_again" };
    if (session.user.grn !== account) return { status: "account_changed" };
    return await act();
  } catch (error) {
    const { message } = refusal(error);
    return { status: "error", message: refusalIn(await readLocale(), message) };
  }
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
