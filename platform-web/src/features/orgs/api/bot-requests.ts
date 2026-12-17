import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { GrnParser, orgPath, refusableRead, type RefusableRead } from "./orgs";

/** A bot an organization asked a member to create (ADR-0257). */
export type BotCreationRequest = components["schemas"]["BotCreationRequest"];

type BotCreationRequestList = components["schemas"]["BotCreationRequestList"];

const PersonParser = z.object({ grn: GrnParser, name: z.string() });

const BotCreationRequestParser = parserFor<BotCreationRequest>()(
  z.object({
    id: z.string(),
    org: z.string(),
    name: z.string(),
    soul: z.string(),
    state: z.enum(["asked", "accepted", "refused", "withdrawn", "lapsed"]),
    ownedBy: z.literal("organization"),
    bot: GrnParser.optional(),
    person: PersonParser,
    requestedBy: PersonParser,
    createdAt: z.string(),
    expiresAt: z.string(),
    decidedAt: z.string().optional(),
  }),
);

const BotCreationRequestListParser = parserFor<BotCreationRequestList>()(
  z.object({ requests: z.array(BotCreationRequestParser) }),
);

/**
 * Every bot the organization asked a member to create, in every state
 * (`iam:bot.request`): another member's read is a refusal, said as one.
 */
export function lookupBotCreationRequests(
  org: string,
): Promise<RefusableRead<BotCreationRequest[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/bot-creation-requests`,
      BotCreationRequestListParser,
    ).then((list) => list.requests),
  );
}
