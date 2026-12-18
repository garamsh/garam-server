import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  parserFor,
} from "@/lib/garam";
import { formatGrn, slugFromGrn } from "@/lib/grn";
import type { components } from "@garam/platform-sdk-ts/api";

import { lookupInstallations, lookupInstances } from "./apps";
import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** A bot the organization declares (ADR-0189). */
export type Bot = { grn: string; name: string };

type DeclarationList = components["schemas"]["DeclarationList"];

const DeclarationListParser = parserFor<DeclarationList>()(
  z.object({
    declarations: z.array(
      z.object({
        id: z.string(),
        instance: z.string(),
        generation: z.number(),
        object: z.record(z.string(), z.unknown()),
        createdAt: z.string(),
        updatedAt: z.string(),
      }),
    ),
  }),
);

/** What names a declared object; a Secret's declares no bot. */
const DeclaredName = z.object({
  kind: z.string(),
  metadata: z.object({ name: z.string() }),
});

/**
 * The bots the organization declares, read from the instances of every
 * installation that hosts bots. A refusal of any of those reads refuses
 * the whole list, so a part is never shown as all of them.
 */
export async function lookupBots(org: string): Promise<RefusableRead<Bot[]>> {
  const installations = await lookupInstallations(org);
  if (installations.status !== "ok") return installations;

  const placed = await Promise.all(
    installations.data
      .filter((installation) => installation.botHosting)
      .map(async (installation) => {
        const slug = slugFromGrn(installation.grn);
        const instances = await lookupInstances(org, slug);
        if (instances.status !== "ok") return [instances];
        return Promise.all(
          instances.data.map((instance) =>
            listInstanceBots(org, slug, slugFromGrn(instance.grn)),
          ),
        );
      }),
  );

  const bots: Bot[] = [];
  for (const read of placed.flat()) {
    if (read.status !== "ok") return read;
    bots.push(
      ...read.data.map(({ id, name }) => ({
        grn: formatGrn(org, "iam", "bot", id),
        name,
      })),
    );
  }
  return { status: "ok", data: bots };
}

/**
 * An instance a bot may be placed on: one of an installation that hosts
 * bots, by the two slugs its declarations are written under.
 */
export type BotPlace = {
  installation: string;
  instance: string;
  name: string;
  defaultCluster: boolean;
};

/**
 * The instances of every installation that hosts bots, the default
 * cluster's first. A refusal of any of those reads refuses the whole
 * list, as `lookupBots` does.
 */
export async function lookupBotPlaces(
  org: string,
): Promise<RefusableRead<BotPlace[]>> {
  const installations = await lookupInstallations(org);
  if (installations.status !== "ok") return installations;
  const reads = await Promise.all(
    installations.data
      .filter((installation) => installation.botHosting)
      .map(async (installation) => {
        const slug = slugFromGrn(installation.grn);
        return { slug, instances: await lookupInstances(org, slug) };
      }),
  );
  const places: BotPlace[] = [];
  for (const { slug, instances } of reads) {
    if (instances.status !== "ok") return instances;
    places.push(
      ...instances.data.map((instance) => ({
        installation: slug,
        instance: slugFromGrn(instance.grn),
        name: instance.name,
        defaultCluster: instance.defaultCluster,
      })),
    );
  }
  places.sort((a, b) => Number(b.defaultCluster) - Number(a.defaultCluster));
  return { status: "ok", data: places };
}

/** A bot declared on one instance, at the generation last written. */
export type DeclaredBot = { id: string; name: string; generation: number };

/** The bots declared on an instance; its other declared objects are not bots. */
export async function listInstanceBots(
  org: string,
  installation: string,
  instance: string,
): Promise<RefusableRead<DeclaredBot[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/installations/${orgPath(installation)}/instances/${orgPath(instance)}/declarations`,
      DeclarationListParser,
    ),
  );
  if (read.status !== "ok") return read;
  return {
    status: "ok",
    data: read.data.declarations.flatMap(({ id, generation, object }) => {
      const { kind, metadata } = DeclaredName.parse(object);
      return kind === "Bot" ? [{ id, name: metadata.name, generation }] : [];
    }),
  };
}

type BotAvailability = components["schemas"]["BotAvailability"];

/** What of garam's judgement of a bot (ADR-0197) the console reads. */
export type Availability = Pick<BotAvailability, "status" | "reason">;

const AvailabilityParser = parserFor<Availability>()(
  z.object({
    status: z.enum(["True", "False", "Unknown"]),
    reason: z.string(),
  }),
);

/**
 * Whether a bot can take a message, or why that is not known: `refused`
 * where the caller may not read it, `unread` where garam gave no answer,
 * a bot deleted since it was listed included, so one bot's read never
 * takes the page down.
 */
export async function lookupBotAvailability(
  org: string,
  bot: string,
): Promise<Availability | "refused" | "unread"> {
  try {
    return await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/bots/${orgPath(bot)}/availability`,
      AvailabilityParser,
    );
  } catch (error) {
    if (error instanceof GaramApiError) {
      return error.status === 403 ? "refused" : "unread";
    }
    if (error instanceof GaramUnreachableError) return "unread";
    throw error;
  }
}
