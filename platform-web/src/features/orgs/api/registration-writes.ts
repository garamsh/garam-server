"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

/** The words of the request's language, for a refusal this module words itself. */
async function words() {
  return translator(await readLocale());
}

/** What a registration control has to show: nothing yet, a refusal, or done. */
export type RegistrationState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "done" };

const BotSchema = z.object({
  org: z.string().min(1),
  bot: z.string().min(1),
});

/**
 * Accepts a member's offer, naming the SOUL version the administrator
 * read: a SOUL revised since is a refusal garam words (409), never a
 * silent acceptance of text nobody read.
 */
export async function approveBotRegistration(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = BotSchema.extend({
    soulVersion: z.coerce.number().int().min(1),
  }).safeParse({
    org: formData.get("org"),
    bot: formData.get("bot"),
    soulVersion: formData.get("soulVersion"),
  });
  if (!parsed.success) {
    return {
      status: "error",
      message: (await words())("registeredBots.approveRefused"),
    };
  }

  const { org, bot, soulVersion } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/registered-bots/${encodeURIComponent(bot)}/approval`,
      z.unknown(),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          soulVersion,
        } satisfies components["schemas"]["BotApproval"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}/registered-bots`, "layout");
  return { status: "done" };
}

/**
 * Ends a registration: refusing a request or an invitation, or ending
 * an active one. The record and its mail are kept (ADR-0251).
 */
export async function endBotRegistration(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = BotSchema.safeParse({
    org: formData.get("org"),
    bot: formData.get("bot"),
  });
  if (!parsed.success) {
    return {
      status: "error",
      message: (await words())("registeredBots.endRefused"),
    };
  }

  const { org, bot } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/registered-bots/${encodeURIComponent(bot)}`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}/registered-bots`, "layout");
  return { status: "done" };
}

/** Invites a member to register a personal bot under a name. */
export async function inviteBotRegistration(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      user: z.string().min(1),
      name: z.string().trim().min(1).max(128),
    })
    .safeParse({
      org: formData.get("org"),
      user: formData.get("user"),
      name: formData.get("name"),
    });
  if (!parsed.success) {
    return {
      status: "error",
      message: (await words())("registeredBots.inviteRefused"),
    };
  }

  const { org, user, name } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/bot-registrations`,
      z.unknown(),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          user,
          name,
        } satisfies components["schemas"]["BotInvitation"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }

  revalidatePath(`/console/orgs/${org}/registered-bots`, "layout");
  return { status: "done" };
}
