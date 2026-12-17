"use server";

import { cookies } from "next/headers";
import { revalidatePath } from "next/cache";

import { LOCALE_COOKIE, isLocale } from "./locale";

/** Remembers the language a person chose, for a year, and redraws the console. */
export async function setLocale(choice: string): Promise<void> {
  if (!isLocale(choice)) return;
  (await cookies()).set(LOCALE_COOKIE, choice, {
    path: "/",
    maxAge: 60 * 60 * 24 * 365,
    sameSite: "lax",
  });
  revalidatePath("/", "layout");
}
