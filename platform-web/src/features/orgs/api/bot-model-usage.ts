import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * An org bot's month of calls to one model through one model route, as
 * its cluster's egress gateway counted them (garam#3103): information,
 * never a plan's limit.
 */
export type BotModelUsage = components["schemas"]["BotModelUsage"];
export type BotModelUsageMonth = components["schemas"]["BotModelUsageMonth"];

const count = z.number().int().nonnegative();

const BotModelUsageMonthParser = parserFor<BotModelUsageMonth>()(
  z.object({
    period: z.string(),
    models: z.array(
      z.object({
        bot: z.string(),
        route: z.string(),
        model: z.string(),
        requests: count,
        inputTokens: count,
        outputTokens: count,
        refused: count,
        limits: count,
        lastLimitAt: z.string().optional(),
      }),
    ),
  }),
);

/**
 * The organization's bots' model usage this month. A refusal is
 * returned rather than answered with not-found: the card says so.
 */
export function readBotModelUsage(
  org: string,
): Promise<RefusableRead<BotModelUsageMonth>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/bot-model-usage`,
      BotModelUsageMonthParser,
    ),
  );
}
