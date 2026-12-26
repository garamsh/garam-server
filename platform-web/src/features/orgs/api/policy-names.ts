import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import { slugFromGrn } from "@/lib/grn";
import type { components } from "@garam/platform-sdk-ts/api";

import {
  lookupAgents,
  lookupGroups,
  lookupOrgMembers,
  lookupProjects,
  type Organization,
  type RefusableRead,
} from "./orgs";

type Schemas = components["schemas"];

const RegistryParser = parserFor<Schemas["Registry"]>()(
  z.object({
    services: z.array(
      parserFor<Schemas["RegistryService"]>()(
        z.object({
          name: z.string(),
          types: z.array(
            parserFor<Schemas["RegistryType"]>()(
              z.object({
                name: z.string(),
                entityType: z.string(),
                parents: z.array(z.string()),
              }),
            ),
          ),
          actions: z.array(
            parserFor<Schemas["RegistryAction"]>()(
              z.object({
                name: z.string(),
                principals: z.array(z.string()),
                resources: z.array(z.string()),
              }),
            ),
          ),
        }),
      ),
    ),
  }),
);

const read = <T>(found: RefusableRead<T[]>): T[] =>
  found.status === "ok" ? found.data : [];

/**
 * What the policy editor offers and names (ADR-0438). A list the caller
 * may not read, or one not answered, offers nothing; the text can still
 * be written.
 */
export async function readPolicyNames(org: string, organization: Organization) {
  const [members, teams, bots, projects, actions] = await Promise.all([
    lookupOrgMembers(org),
    lookupGroups(org),
    lookupAgents(org),
    lookupProjects(org),
    garamFetchAuthenticated("/registry", RegistryParser)
      .then((registry) =>
        registry.services.flatMap((service) => service.actions),
      )
      .catch(() => []),
  ]);
  return {
    org: { grn: organization.grn, name: organization.name },
    members: read(members).map((one) => ({
      grn: one.userGrn,
      name: one.nickname ?? slugFromGrn(one.userGrn),
    })),
    teams: read(teams).map((one) => ({ grn: one.grn, name: one.name })),
    bots: read(bots).map((one) => ({
      grn: one.grn,
      name: one.name ?? slugFromGrn(one.grn),
    })),
    projects: read(projects).map((one) => ({ grn: one.grn, name: one.name })),
    actions: actions.map((action) => action.name),
    catalogue: actions,
  };
}
