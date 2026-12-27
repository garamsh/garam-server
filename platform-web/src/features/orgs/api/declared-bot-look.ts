"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath } from "./orgs";

/** A refusal said in the server's words, or the look kept. */
export type SetBotLookState =
  { status: "error"; message: string } | { status: "saved" };

const Part = z.string().min(1).nullable();
const Look = z.object({
  color: z.string().min(1),
  head: Part,
  face: Part,
  tool: Part,
});

/**
 * Keeps how a declared bot is drawn (`setDeclaredBotLook`). It is no
 * part of the declaration, so the bot is not started again. An empty
 * slot is left out of what is sent.
 */
export async function setBotLook(
  org: string,
  bot: string,
  look: z.input<typeof Look>,
): Promise<SetBotLookState> {
  const { color, head, face, tool } = Look.parse(look);
  try {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}/look`,
      z.unknown(),
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          color,
          head: head ?? undefined,
          face: face ?? undefined,
          tool: tool ?? undefined,
        } satisfies components["schemas"]["BotLook"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}`, "layout");
  return { status: "saved" };
}
