import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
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
            declaredBots(org, slug, slugFromGrn(instance.grn)),
          ),
        );
      }),
  );

  const bots: Bot[] = [];
  for (const read of placed.flat()) {
    if (read.status !== "ok") return read;
    bots.push(...read.data);
  }
  return { status: "ok", data: bots };
}

async function declaredBots(
  org: string,
  installation: string,
  instance: string,
): Promise<RefusableRead<Bot[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/installations/${orgPath(installation)}/instances/${orgPath(instance)}/declarations`,
      DeclarationListParser,
    ),
  );
  if (read.status !== "ok") return read;
  return {
    status: "ok",
    data: read.data.declarations.flatMap(({ id, object }) => {
      const { kind, metadata } = DeclaredName.parse(object);
      return kind === "Bot"
        ? [{ grn: formatGrn(org, "iam", "bot", id), name: metadata.name }]
        : [];
    }),
  };
}
