import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { lookupBotPlaces } from "./bots";
import { orgPath } from "./orgs";

/**
 * What the console edits of a bot's declaration, and where it is
 * written. Nothing else of the declared object leaves the server.
 */
export type BotDeclaration = {
  installation: string;
  instance: string;
  generation: number;
  harness?: string;
  auth?: "apiKey" | "subscription";
  model?: string;
  accounts?: string[];
};

type Declaration = components["schemas"]["Declaration"];

/** A declared object with every member kept, known here or not. */
export const DeclarationParser = parserFor<Declaration>()(
  z.object({
    id: z.string(),
    instance: z.string(),
    generation: z.number(),
    object: z.record(z.string(), z.unknown()),
    createdAt: z.string(),
    updatedAt: z.string(),
  }),
);

export function declarationPath(
  org: string,
  installation: string,
  instance: string,
  id: string,
): string {
  return `/orgs/${orgPath(org)}/installations/${orgPath(installation)}/instances/${orgPath(instance)}/declarations/${encodeURIComponent(id)}`;
}

const Edited = z.object({
  spec: z.object({
    agent: z
      .object({
        harness: z.string().optional(),
        auth: z.enum(["apiKey", "subscription"]).optional(),
        model: z.string().optional(),
        accounts: z.array(z.string()).optional(),
      })
      .optional(),
  }),
});

/**
 * The declaration of a bot the organization declares on one of its
 * places, or null: a bot declared nowhere, or one the caller may not
 * read or garam does not answer for, which is then not offered.
 */
export async function readBotDeclaration(
  org: string,
  bot: string,
): Promise<BotDeclaration | null> {
  const places = await lookupBotPlaces(org);
  if (places.status !== "ok") return null;
  for (const { installation, instance } of places.data) {
    try {
      const { generation, object } = await garamFetchAuthenticated(
        declarationPath(org, installation, instance, bot),
        DeclarationParser,
      );
      if (object.kind !== "Bot") return null;
      // A shape this console does not know is not offered to edit.
      const edited = Edited.safeParse(object);
      if (!edited.success) return null;
      return { installation, instance, generation, ...edited.data.spec.agent };
    } catch (error) {
      if (!(error instanceof GaramApiError)) throw error;
      // Declared on another place, or on none.
      if (error.status !== 404) return null;
    }
  }
  return null;
}
