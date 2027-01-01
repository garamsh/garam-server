import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { GrnParser, orgPath, refusableRead, type RefusableRead } from "./orgs";

/** A connection a bot can have, and whether it has it (ADR-0477). */
export type BotConnection = components["schemas"]["BotConnection"];

/** Who a bot's asks go to, and whether somebody else can be named. */
export type BotAnswerer = components["schemas"]["BotAnswerer"];

export const BotConnectionParser = parserFor<BotConnection>()(
  z.object({
    connection: z.string(),
    provider: z.string(),
    account: z.string().optional(),
    given: z.boolean(),
    value: z.string().optional(),
    noValue: z.string().optional(),
    unusable: z.string().optional(),
    attribution: z
      .object({ name: z.string(), url: z.string(), mark: z.string() })
      .optional(),
    personOnly: z.boolean().optional(),
  }),
);

const BotConnectionListParser = parserFor<
  components["schemas"]["BotConnectionList"]
>()(z.object({ connections: z.array(BotConnectionParser) }));

export const BotAnswererParser = parserFor<BotAnswerer>()(
  z.object({
    answerer: z
      .object({
        id: GrnParser,
        name: z.string(),
        bot: z.boolean(),
        look: z
          .object({
            color: z.string(),
            head: z.string().optional(),
            face: z.string().optional(),
            tool: z.string().optional(),
          })
          .optional(),
      })
      .optional(),
    settable: z.boolean(),
    hasEmail: z.boolean().optional(),
  }),
);

/** The address of what a bot is given, for its reads and writes. */
export function botPath(org: string, bot: string): string {
  return `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}`;
}

/**
 * A read of what a bot has. garam answers 404 for a bot it holds no
 * record of, which takes that part off the page and not the page down.
 */
export async function held<T>(
  read: Promise<T>,
): Promise<RefusableRead<T> | { status: "absent" }> {
  try {
    return await refusableRead(
      read.catch((error) => {
        if (error instanceof GaramApiError && error.status === 404) {
          return Promise.reject(new NoSuchBot());
        }
        return Promise.reject(error);
      }),
    );
  } catch (error) {
    if (error instanceof NoSuchBot) return { status: "absent" };
    throw error;
  }
}

class NoSuchBot extends Error {}

/** The connections a bot can have; takes `iam:bot.configure`. */
export async function listBotConnections(org: string, bot: string) {
  const read = await held(
    garamFetchAuthenticated(
      `${botPath(org, bot)}/connections`,
      BotConnectionListParser,
    ),
  );
  return read.status === "ok"
    ? { status: "ok" as const, data: read.data.connections }
    : read;
}

/** Who the bot's asks go to; takes `iam:bot.configure`. */
export function getBotAnswerer(org: string, bot: string) {
  return held(
    garamFetchAuthenticated(`${botPath(org, bot)}/answerer`, BotAnswererParser),
  );
}
