"use server";

import { cookies } from "next/headers";
import { revalidatePath } from "next/cache";

import { LOCALE_COOKIE, LOCALE_SYSTEM, isLocale } from "./locale";

/**
 * Remembers the language a person chose, for a year, and redraws the
 * console. `system` forgets the choice, so the browser's own language
 * words it again (ADR-0256).
 */
export async function setLocale(choice: string): Promise<void> {
  if (choice === LOCALE_SYSTEM) {
    (await cookies()).delete(LOCALE_COOKIE);
    revalidatePath("/", "layout");
    return;
  }
  if (!isLocale(choice)) return;
  (await cookies()).set(LOCALE_COOKIE, choice, {
    path: "/",
    maxAge: 60 * 60 * 24 * 365,
    sameSite: "lax",
  });
  revalidatePath("/", "layout");
}
