"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";

/** What the delete dialog has to show: nothing, done, or a refusal. */
export type DeletePersonalBotState =
  | { status: "idle" }
  | { status: "done" }
  | { status: "error"; message: string };

const Schema = z.object({
  bot: z.string().min(1),
  pc: z.string().min(1).optional(),
});

/**
 * Deletes garam's record of one of the person's own bots. A record that
 * names a PC is deleted only by a request that names it. One garam no
 * longer holds is deleted already.
 */
export async function deletePersonalBot(
  _state: DeletePersonalBotState,
  formData: FormData,
): Promise<DeletePersonalBotState> {
  const parsed = Schema.safeParse({
    bot: formData.get("bot"),
    pc: formData.get("pc") ?? undefined,
  });
  if (!parsed.success) {
    return { status: "error", message: "Name the bot to delete." };
  }

  const { bot, pc } = parsed.data;
  const named = pc === undefined ? "" : `?${new URLSearchParams({ pc })}`;
  try {
    await garamFetchAuthenticated(
      `/me/bots/${encodeURIComponent(bot)}${named}`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    if (!(error instanceof GaramApiError && error.status === 404)) {
      return refusal(error);
    }
  }

  revalidatePath("/console/bots");
  return { status: "done" };
}
