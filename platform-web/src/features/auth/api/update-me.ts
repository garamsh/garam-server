"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";

/** Nothing where the nickname was kept, or what refused it. */
export type RenameState = { error?: string };

const Nickname = z.string().trim().min(1);

/** Changes the signed-in person's nickname. */
export async function renameMe(nickname: string): Promise<RenameState> {
  try {
    await garamFetchAuthenticated("/me", z.unknown(), {
      method: "PATCH",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ nickname: Nickname.parse(nickname) }),
    });
  } catch (error) {
    return { error: refusal(error).message };
  }
  // The name stands in the menu as well.
  revalidatePath("/console", "layout");
  return {};
}
