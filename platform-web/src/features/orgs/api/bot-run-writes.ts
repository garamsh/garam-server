"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { botRefusal } from "./bot-refusal";
import { orgPath } from "./orgs";

/**
 * What stopping or starting bots answered: each bot garam refused, by
 * its identifier, with the reason in the console's words.
 */
export type RunBotsState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "done"; refused: { bot: string; message: string }[] };

const RunSchema = z.object({
  org: z.string().min(1),
  act: z.enum(["stop", "start"]),
  bots: z.array(z.string().min(1)).min(1),
});

/**
 * Stops each bot named, or starts it again, one request each, since
 * garam takes one bot per request. A refusal for one bot does not stop
 * the rest.
 */
export async function runBots(
  _state: RunBotsState,
  formData: FormData,
): Promise<RunBotsState> {
  const asked = RunSchema.safeParse({
    org: formData.get("org"),
    act: formData.get("act"),
    bots: formData.getAll("bot"),
  });
  if (!asked.success) {
    return { status: "error", message: "Name the bots to stop or start." };
  }
  const { org, act, bots } = asked.data;
  const refused: { bot: string; message: string }[] = [];
  for (const bot of bots) {
    const path =
      act === "stop"
        ? `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}/stop`
        : `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}/start`;
    try {
      await garamFetchAuthenticated(path, z.unknown(), { method: "POST" });
      revalidatePath(`/console/orgs/${org}/agents/${bot}`);
    } catch (error) {
      refused.push({ bot, message: await refusedRun(act, error) });
    }
  }
  revalidatePath(`/console/orgs/${org}/agents`);
  return { status: "done", refused };
}

/** Why one bot was not stopped or started. */
async function refusedRun(
  act: "stop" | "start",
  error: unknown,
): Promise<string> {
  // A start garam answers 409 with no reason is of a bot not stopped.
  if (
    act === "start" &&
    error instanceof GaramApiError &&
    error.status === 409 &&
    error.reason === undefined
  ) {
    return translator(await readLocale())("agentPage.run.notStopped");
  }
  return (await botRefusal(error)).message;
}
