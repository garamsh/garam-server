"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { botPath } from "./bot-connections";
import { BotEmailParser } from "./bot-email";

/** What of a bot's mail a refused save is about, where the form says it. */
export type BotEmailProblem =
  | "changed"
  | "name"
  | "nameReserved"
  | "nameUsed"
  | "addressNeeded"
  | "domain"
  | "nobody"
  | "reader";

/**
 * What the form of a bot's mail has to show. `version` is the one a next
 * save names: the one garam answered a save with, which a refusal keeps.
 */
export type BotEmailState =
  | { status: "idle"; version?: number }
  | { status: "saved"; version?: number }
  | {
      status: "error";
      message: string;
      problem?: BotEmailProblem;
      version?: number;
    };

/** What naming who is responsible for a bot's mail has to show. */
export type NameResponsibleState =
  | { status: "idle" }
  | { status: "saved" }
  | { status: "error"; message: string };

const PROBLEMS: Record<string, BotEmailProblem> = {
  "email.settings_changed": "changed",
  "email.address_reserved": "nameReserved",
  "email.address_used": "nameUsed",
  "email.domain_state": "domain",
  "email.responsible": "nobody",
  "email.reader": "reader",
};

// garam gives no reason for a name that is no name of an address, or for
// mail turned on with no address. The form sends no other bad value.
function problemOf(error: unknown, chose: boolean) {
  if (!(error instanceof GaramApiError)) return undefined;
  if (error.reason) return PROBLEMS[error.reason.code];
  if (error.status !== 400) return undefined;
  return chose ? "name" : "addressNeeded";
}

const SettingsSchema = z.object({
  org: z.string().min(1),
  bot: z.string().min(1),
  on: z.enum(["true", "false"]),
  value: z.enum(["allow", "ask"]),
  version: z.coerce.number().int().min(0),
  name: z.string().trim().toLowerCase(),
  domain: z.string(),
  readers: z.array(z.string().min(1)),
});

/**
 * Turns a bot's mail on or off, with its whole settings: a reader left
 * out is taken off. An address is chosen only where the form names one.
 */
export async function setBotEmail(
  state: BotEmailState,
  formData: FormData,
): Promise<BotEmailState> {
  const parsed = SettingsSchema.safeParse({
    org: formData.get("org"),
    bot: formData.get("bot"),
    on: formData.get("on"),
    value: formData.get("value"),
    version: formData.get("version"),
    name: formData.get("name") ?? "",
    domain: formData.get("domain") ?? "",
    readers: formData.getAll("reader"),
  });
  if (!parsed.success) return { status: "idle", version: state.version };
  const { org, bot, on, value, version, name, domain, readers } = parsed.data;
  const chose = name !== "";
  let saved;
  try {
    saved = await garamFetchAuthenticated(
      `${botPath(org, bot)}/email`,
      BotEmailParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          on: on === "true",
          value,
          version,
          ...(chose && { address: { name, domain } }),
          readers,
        } satisfies components["schemas"]["BotEmailSettings"]),
      },
    );
  } catch (error) {
    return {
      ...refusal(error),
      problem: problemOf(error, chose),
      version,
    };
  }
  revalidatePath(`/console/orgs/${org}/agents/${bot}`);
  revalidatePath(`/console/orgs/${org}/registered-bots/${bot}`);
  return { status: "saved", version: saved.version };
}

const ResponsibleSchema = z.object({
  org: z.string().min(1),
  bot: z.string().min(1),
  responsible: z.string().min(1),
});

/** Names who is responsible for a bot's mail that nobody is. */
export async function nameBotEmailResponsible(
  _state: NameResponsibleState,
  formData: FormData,
): Promise<NameResponsibleState> {
  const parsed = ResponsibleSchema.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return { status: "idle" };
  const { org, bot, responsible } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `${botPath(org, bot)}/email/responsible`,
      BotEmailParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          responsible,
        } satisfies components["schemas"]["BotEmailResponsible"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/connectors`, "layout");
  return { status: "saved" };
}
