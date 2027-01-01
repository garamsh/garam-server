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
import { isGaramTool } from "./task-tool";

/**
 * What the console edits of a bot's declaration, and where it is
 * written. Nothing else of the declared object leaves the server.
 */
export type BotDeclaration = {
  installation: string;
  instance: string;
  generation: number;
  /** What the bot does in the organization, as it was declared. */
  role?: string;
  harness?: string;
  auth?: "apiKey" | "subscription";
  model?: string;
  accounts?: string[];
  /** Whether it may use a paid key, as a model route's is. */
  paidKeys?: boolean;
  /**
   * The size of the workspace its engine runs in, a member left out
   * taking the cluster's default. Absent where the bot's workspace is
   * not of its own template, which names no size to change.
   */
  size?: WorkspaceSize;
  /** The tools its permissions name. */
  tools?: DeclaredTool[];
  /** The Secret keys it may use, by name; garam holds no value. */
  secrets?: string[];
  /** Whether someone stopped it and nobody started it since. */
  paused?: boolean;
};

/** A declared tool: its MCP server and the Secret key it takes. */
export type DeclaredTool = {
  name: string;
  server?: string;
  secret?: string;
  /** garam's own tool, which the console does not remove. */
  builtin?: boolean;
};

/** A workspace's requests, as Kubernetes quantities (`bot/api`). */
export type WorkspaceSize = { cpu?: string; memory?: string; disk?: string };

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
        paidKeys: z.boolean().optional(),
      })
      .optional(),
    workspaces: z
      .array(
        z.object({
          template: z
            .object({
              resources: z
                .object({
                  cpu: z.string().optional(),
                  memory: z.string().optional(),
                  disk: z.string().optional(),
                })
                .optional(),
            })
            .optional(),
        }),
      )
      .optional(),
  }),
});

/**
 * Read apart from the edited members, so that a shape unknown here
 * hides only these.
 */
const Reached = z.object({
  tools: z
    .array(
      z.object({
        name: z.string(),
        server: z.string().optional(),
        secretRef: z.string().optional(),
      }),
    )
    .catch([]),
  secrets: z.array(z.string().catch("")).catch([]),
});

const Persona = z.object({ persona: z.object({ role: z.string() }) });

function role(spec: unknown) {
  const read = Persona.safeParse(spec);
  return read.success ? { role: read.data.persona.role } : {};
}

const Words = z.object({
  workspaceStop: z.iso.datetime({ offset: true }),
  workspaceStart: z.iso.datetime({ offset: true }).optional(),
});

/** Interface 1's PAUSE-1: the stop holds unless a later start ends it. */
function paused(spec: unknown) {
  const read = Words.safeParse(spec);
  if (!read.success) return {};
  const { workspaceStop, workspaceStart } = read.data;
  return {
    paused:
      workspaceStart === undefined ||
      Date.parse(workspaceStart) <= Date.parse(workspaceStop),
  };
}

function reached(spec: unknown) {
  const read = z.object({ permissions: Reached }).safeParse(spec);
  if (!read.success) return {};
  const { tools, secrets } = read.data.permissions;
  return {
    ...(tools.length > 0
      ? {
          tools: tools.map((tool) => ({
            name: tool.name,
            server: tool.server,
            secret: tool.secretRef,
            builtin: isGaramTool(tool),
          })),
        }
      : {}),
    ...(secrets.some(Boolean) ? { secrets: secrets.filter(Boolean) } : {}),
  };
}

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
      return editable(installation, instance, generation, object);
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
    const { generation, object } = await garamFetchAuthenticated(
      declarationPath(org, installation, instance, bot),
      DeclarationParser,
    );
    const data =
      object.kind === "Bot"
        ? editable(installation, instance, generation, object)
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
): BotDeclaration | null {
  const edited = Edited.safeParse(object);
  if (!edited.success) return null;
  const { agent, workspaces } = edited.data.spec;
  // The first workspace with a template of its own is the engine's
  // where the console declared the bot.
  const template = workspaces?.find((w) => w.template)?.template;
  return {
    installation,
    instance,
    generation,
    ...agent,
    ...role(object.spec),
    ...reached(object.spec),
    ...paused(object.spec),
    ...(template ? { size: template.resources ?? {} } : {}),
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
