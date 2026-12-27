"use server";

import { z } from "zod";

import { GaramApiError, garamRequest, parserFor, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import type { components } from "@garam/platform-sdk-ts/api";
import {
  DEFAULT_RETURN_PATH,
  safeLandingPath,
} from "@garam/platform-sdk-ts/return-path";

import { refusalIn } from "../refusal-words";
import { AUTH_WORDS } from "../words";
import { keepSignIn, signInHeaders } from "./sign-in-request";

const Account = parserFor<components["schemas"]["HeldAccount"]>()(
  z.object({
    user: z.object({ grn: z.string(), nickname: z.string() }),
    next: z.string(),
  }),
);

/** What came of making the account of the held sign-in. */
export type HeldAccountOutcome =
  | { status: "redirect"; to: string }
  // Nothing is held any longer.
  | { status: "lapsed" }
  // An account has the address, which the person was not told of yet.
  | { status: "account_elsewhere" }
  | { status: "error"; message: string };

/**
 * Makes the account of the sign-in held for this browser and signs in to
 * it (garam ADR-0462 decision 10). `separate` says that the person was told
 * an account has the address, and wants another.
 */
export async function makeHeldAccount({
  ageConfirmed,
  separate,
}: {
  ageConfirmed: boolean;
  separate: boolean;
}): Promise<HeldAccountOutcome> {
  const locale = await readLocale();
  try {
    const response = await garamRequest("/auth/held/account", {
      method: "POST",
      headers: await signInHeaders(),
      body: JSON.stringify({
        ageConfirmed: ageConfirmed === true,
        separate: separate === true,
      } satisfies components["schemas"]["HeldAccountRequest"]),
    });
    await keepSignIn(response);
    const { next } = Account.parse(await response.json());
    return {
      status: "redirect",
      to: safeLandingPath(next) ?? DEFAULT_RETURN_PATH,
    };
  } catch (error) {
    if (error instanceof GaramApiError) {
      if (error.status === 404) return { status: "lapsed" };
      if (error.reason?.code === "account_elsewhere") {
        return { status: "account_elsewhere" };
      }
      if (error.reason?.code === "account_erasing") {
        return { status: "error", message: AUTH_WORDS[locale].accountErasing };
      }
    }
    const { message } = refusal(error);
    return { status: "error", message: refusalIn(locale, message) };
  }
}
