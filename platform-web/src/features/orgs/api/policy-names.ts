import { z } from "zod";

import { directoryAgents, agentDisplayName } from "../agent-directory";
import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import { slugFromGrn } from "@/lib/grn";
import type { components } from "@garam/platform-sdk-ts/api";

import { lookupApps, lookupInstallations, lookupInstances } from "./apps";
import { lookupChatBots } from "./chat";
import {
  lookupAgents,
  lookupOperators,
  lookupGroups,
  lookupOrgMembers,
  lookupProjects,
  type Organization,
  type RefusableRead,
} from "./orgs";
import { lookupRegisteredBots } from "./registered-bots";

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
 * The organization's bots from the three places they are read: the
 * records, the ones registered from a PC and the ones declared on
 * clusters. A source that does not answer offers none of its own.
 */
async function bots(org: string) {
  const [agents, registered, cluster] = await Promise.all([
    lookupAgents(org),
    lookupRegisteredBots(org),
    lookupChatBots(org),
  ]);
  const none = { status: "forbidden" } as const;
  const listed = directoryAgents({
    agents: agents.status === "ok" ? agents : none,
    registered: registered.status === "ok" ? registered : none,
  }).map((bot) => ({
    grn: bot.grn,
    name: agentDisplayName(bot),
  }));
  const declared = read(cluster)
    .filter((bot) => !listed.some((one) => one.grn === bot.grn))
    .map((bot) => ({ grn: bot.grn, name: bot.name }));
  return [...listed, ...declared];
}

/** Installed connectors and their clusters, by name. */
async function connectors(org: string) {
  const [found, apps] = await Promise.all([
    lookupInstallations(org),
    lookupApps(org),
  ]);
  const appNames = new Map(read(apps).map((app) => [app.grn, app.name]));
  const installations = read(found).map((one) => ({
    grn: one.grn,
    name: appNames.get(one.appGrn) ?? slugFromGrn(one.grn),
  }));
  const instances = await Promise.all(
    read(found).map((one) => lookupInstances(org, slugFromGrn(one.grn))),
  );
  const clusters = instances
    .flatMap(read)
    .map((one) => ({ grn: one.grn, name: one.name }));
  return { installations, clusters };
}

/**
 * What the policy editor offers and names (ADR-0438). A list the caller
 * may not read, or one not answered, offers nothing; the text can still
 * be written.
 */
export async function readPolicyNames(org: string, organization: Organization) {
  const [members, teams, agents, projects, operators, installed, actions] =
    await Promise.all([
      lookupOrgMembers(org),
      lookupGroups(org),
      bots(org),
      lookupProjects(org),
      lookupOperators(org),
      connectors(org),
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
    bots: agents,
    projects: read(projects).map((one) => ({ grn: one.grn, name: one.name })),
    operators: read(operators).map((one) => ({
      grn: one.grn,
      name: one.name,
    })),
    ...installed,
    actions: actions.map((action) => action.name),
    catalogue: actions,
  };
}
