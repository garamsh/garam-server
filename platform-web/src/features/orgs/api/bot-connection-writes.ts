"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import {
  BotAnswererParser,
  BotConnectionParser,
  botPath,
} from "./bot-connections";

/** What a change of a bot's connectors has to show. */
export type BotConnectorState =
  | { status: "idle" }
  | { status: "saved" }
  | { status: "error"; message: string };

const Bot = z.object({ org: z.string().min(1), bot: z.string().min(1) });

const Connection = Bot.extend({ connection: z.string().min(1) });

const Value = Connection.extend({ value: z.enum(["allow", "ask"]) });

const Answerer = Bot.extend({ answerer: z.string().min(1) });

async function write(
  { org, bot }: z.infer<typeof Bot>,
  send: () => Promise<unknown>,
): Promise<BotConnectorState> {
  try {
    await send();
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/agents/${bot}`);
  revalidatePath(`/console/orgs/${org}/registered-bots/${bot}`);
  return { status: "saved" };
}

function connectionPath(of: z.infer<typeof Connection>): string {
  return `${botPath(of.org, of.bot)}/connections/${encodeURIComponent(of.connection)}`;
}

/** Gives a bot a connection, or sets whether it asks first. */
export async function setBotConnection(
  _state: BotConnectorState,
  formData: FormData,
): Promise<BotConnectorState> {
  const parsed = Value.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return { status: "idle" };
  const { value } = parsed.data;
  return write(parsed.data, () =>
    garamFetchAuthenticated(connectionPath(parsed.data), BotConnectionParser, {
      method: "PUT",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        value,
      } satisfies components["schemas"]["BotConnectionSettings"]),
    }),
  );
}

/** Takes a connection from a bot. */
export async function removeBotConnection(
  _state: BotConnectorState,
  formData: FormData,
): Promise<BotConnectorState> {
  const parsed = Connection.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return { status: "idle" };
  return write(parsed.data, () =>
    garamFetchAuthenticated(connectionPath(parsed.data), z.unknown(), {
      method: "DELETE",
    }),
  );
}

/** Names who a bot's asks go to. */
export async function setBotAnswerer(
  _state: BotConnectorState,
  formData: FormData,
): Promise<BotConnectorState> {
  const parsed = Answerer.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return { status: "idle" };
  const { org, bot, answerer } = parsed.data;
  return write(parsed.data, () =>
    garamFetchAuthenticated(
      `${botPath(org, bot)}/answerer`,
      BotAnswererParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          answerer,
        } satisfies components["schemas"]["BotAnswererSettings"]),
      },
    ),
  );
}
