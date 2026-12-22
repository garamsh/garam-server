import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  parserFor,
} from "@/lib/garam";
import { slugFromGrn } from "@/lib/grn";
import type { components } from "@garam/platform-sdk-ts/api";

import { lookupBotPlaces } from "./bots";
import { orgPath, type RefusableRead } from "./orgs";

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
  /** Whether it may use a paid key, as a model route's is. */
  paidKeys?: boolean;
  /** What the bot is for, as its persona says it. */
  role?: string;
  /** The workspaces it is given, by name. */
  workspaces?: string[];
  createdAt?: string;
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
    persona: z.object({ role: z.string().optional() }).optional(),
    workspaces: z.array(z.object({ name: z.string() })).optional(),
    agent: z
      .object({
        harness: z.string().optional(),
        auth: z.enum(["apiKey", "subscription"]).optional(),
        model: z.string().optional(),
        accounts: z.array(z.string()).optional(),
        paidKeys: z.boolean().optional(),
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
      const { generation, object, createdAt } = await garamFetchAuthenticated(
        declarationPath(org, installation, instance, bot),
        DeclarationParser,
      );
      if (object.kind !== "Bot") return null;
      return editable(installation, instance, generation, object, createdAt);
    } catch (error) {
      if (!(error instanceof GaramApiError)) throw error;
      // Declared on another place, or on none.
      if (error.status !== 404) return null;
    }
  }
  return null;
}

/**
 * The declaration of a bot known to be declared on the instance of GRN
 * `instanceGrn`, read from that instance alone, so another one refusing
 * or not answering says nothing of it. Null where there is nothing this
 * console edits; a refused or unanswered read is told apart from that.
 */
export async function readDeclarationOn(
  org: string,
  instanceGrn: string,
  bot: string,
): Promise<RefusableRead<BotDeclaration | null>> {
  const places = await lookupBotPlaces(org);
  if (places.status !== "ok") return places;
  const instance = slugFromGrn(instanceGrn);
  const place = places.data.find((p) => p.instance === instance);
  if (!place) return { status: "ok", data: null };
  const { installation } = place;
  try {
    const { generation, object, createdAt } = await garamFetchAuthenticated(
      declarationPath(org, installation, instance, bot),
      DeclarationParser,
    );
    const data =
      object.kind === "Bot"
        ? editable(installation, instance, generation, object, createdAt)
        : null;
    return { status: "ok", data };
  } catch (error) {
    if (error instanceof GaramUnreachableError)
      return { status: "unreachable" };
    if (!(error instanceof GaramApiError)) throw error;
    if (error.status === 404) return { status: "ok", data: null };
    return { status: error.status === 403 ? "forbidden" : "unreachable" };
  }
}

/** A declared Bot as this console edits it; null for a shape it does not know. */
function editable(
  installation: string,
  instance: string,
  generation: number,
  object: Record<string, unknown>,
  createdAt: string,
): BotDeclaration | null {
  const edited = Edited.safeParse(object);
  if (!edited.success) return null;
  const { agent, persona, workspaces } = edited.data.spec;
  return {
    installation,
    instance,
    generation,
    createdAt,
    ...agent,
    ...(persona?.role ? { role: persona.role } : {}),
    ...(workspaces ? { workspaces: workspaces.map((w) => w.name) } : {}),
  };
}

/**
 * Whether a bot is declared with no way to a model: it signs in by a key
 * and may not use a paid one, which is what every model route holds
 * (garam `bot/operator/internal/workspaceaccess/issuer.go`), so it runs
 * and never answers. False where that cannot be read.
 */
export async function lacksModel(
  org: string,
  instanceGrn: string,
  bot: string,
): Promise<boolean> {
  const read = await readDeclarationOn(org, instanceGrn, bot);
  return (
    read.status === "ok" &&
    read.data !== null &&
    read.data.auth !== "subscription" &&
    read.data.paidKeys !== true
  );
}
