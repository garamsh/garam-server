import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { refusableRead, type RefusableRead } from "./orgs";

type Schemas = components["schemas"];

/** A bot that is the signed-in person's own, of no organization. */
export type PersonalBot = Schemas["PersonalBot"];

const PersonalBotListParser = parserFor<Schemas["PersonalBotList"]>()(
  z.object({
    bots: z.array(
      z.object({
        grn: z.string(),
        name: z.string(),
        displayName: z.string().optional(),
        look: z.custom<Schemas["BotLook"]>().optional(),
        createdAt: z.string(),
        switchedOffAt: z.string().optional(),
        pc: z.string().optional(),
        pcName: z.string().optional(),
        ai: z
          .object({ engine: z.string(), model: z.string().optional() })
          .optional(),
        // A state this build does not know is one it does not say: the
        // list is read all the same.
        status: z
          .enum(["online", "away", "offline", "working"])
          .optional()
          .catch(undefined),
      }),
    ),
  }),
);

/** The person's personal bots, oldest first. */
export function lookupPersonalBots(): Promise<
  RefusableRead<Schemas["PersonalBotList"]>
> {
  return refusableRead(
    garamFetchAuthenticated("/me/bots", PersonalBotListParser),
  );
}
