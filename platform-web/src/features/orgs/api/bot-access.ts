import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * One time a registered bot's owner, or a personal bot acting for them,
 * opened its mailbox, its chat or its key (ADR-0255).
 */
export type BotAccess = components["schemas"]["OrgBotAccess"];
export type BotAccessList = components["schemas"]["OrgBotAccessList"];

const BotAccessListParser = parserFor<BotAccessList>()(
  z.object({
    entries: z.array(
      z.object({
        id: z.string(),
        bot: z.string(),
        botName: z.string(),
        actor: z.enum(["owner", "personal_bot"]),
        target: z.enum(["mailbox", "chat", "credential"]),
        openedAt: z.string(),
        recordedAt: z.string(),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);

/**
 * The newest openings of the organization's registered bots
 * (ADR-0282), an administrator's to read.
 */
export function lookupBotAccess(
  org: string,
): Promise<RefusableRead<BotAccessList>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/registered-bot-access`,
      BotAccessListParser,
    ),
  );
}
