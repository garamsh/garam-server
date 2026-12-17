import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { GrnParser, orgPath, refusableRead, type RefusableRead } from "./orgs";

/** A personal bot registered with, or offered to, an organization (ADR-0251). */
export type RegisteredBot = components["schemas"]["RegisteredBot"];

type RegisteredBotList = components["schemas"]["RegisteredBotList"];

const RegisteredBotParser = parserFor<RegisteredBot>()(
  z.object({
    grn: GrnParser,
    name: z.string(),
    state: z.enum(["requested", "invited", "active", "ended"]),
    startedBy: z.enum(["owner", "organization"]),
    runsOn: z.enum(["member_pc", "cluster"]).optional(),
    isolation: z.enum(["isolated", "on_this_pc"]).optional(),
    notice: z.string().optional(),
    soul: z.string().optional(),
    soulVersion: z.number().optional(),
    owner: z.object({ grn: GrnParser, name: z.string() }),
    createdAt: z.string(),
    decidedAt: z.string().optional(),
    placeChangedAt: z.string().optional(),
    endedAt: z.string().optional(),
  }),
);

const RegisteredBotListParser = parserFor<RegisteredBotList>()(
  z.object({ bots: z.array(RegisteredBotParser) }),
);

/** The bots registered with an organization and active (`member` role). */
export function lookupRegisteredBots(
  org: string,
): Promise<RefusableRead<RegisteredBot[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/registered-bots`,
      RegisteredBotListParser,
    ).then((list) => list.bots),
  );
}

/** Every registration of an organization, in every state. */
export function lookupBotRegistrations(
  org: string,
): Promise<RefusableRead<RegisteredBot[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/bot-registrations`,
      RegisteredBotListParser,
    ).then((list) => list.bots),
  );
}

/**
 * One registration with its SOUL, which only its owner and an
 * administrator read: another member's read is a refusal, said as one.
 */
export function lookupBotRegistration(
  org: string,
  bot: string,
): Promise<RefusableRead<RegisteredBot>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/registered-bots/${orgPath(bot)}`,
      RegisteredBotParser,
    ),
  );
}
