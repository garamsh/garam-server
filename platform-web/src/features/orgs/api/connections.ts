import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { GrnParser, orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * An app the deployment lets an organization connect, with the scopes it
 * asks by default and the hosts its token is sent to (ADR-0342).
 */
export type ConnectionProvider = components["schemas"]["ConnectionProvider"];

/**
 * One app the organization connected: who connected it, whether its
 * grant still renews, and which bots may be given its access token. The
 * tokens themselves are never answered (ADR-0342).
 */
export type Connection = components["schemas"]["Connection"];

const ConnectionProviderListParser = parserFor<
  components["schemas"]["ConnectionProviderList"]
>()(
  z.object({
    providers: z.array(
      z.object({
        id: z.string(),
        displayName: z.string(),
        scopes: z.array(z.string()),
        hosts: z.array(z.string()),
        attribution: z
          .object({ name: z.string(), url: z.string(), mark: z.string() })
          .optional(),
        personOnly: z.boolean().optional(),
        slackApp: z.boolean().optional(),
        everyScope: z.boolean().optional(),
        chosenThereForEveryone: z.boolean().optional(),
      }),
    ),
  }),
);

export const ConnectionParser = parserFor<Connection>()(
  z.object({
    name: z.string(),
    provider: z.string(),
    scopes: z.array(z.string()),
    connectedBy: z.string(),
    connectedAt: z.string(),
    status: z.enum(["connected", "reconnect_needed"]),
    allowList: z.object({ allBots: z.boolean(), bots: z.array(z.string()) }),
    account: z.string().optional(),
    slackApp: z.boolean().optional(),
    givenBots: z
      .array(z.object({ bot: GrnParser, value: z.string().optional() }))
      .optional(),
  }),
);

const ConnectionListParser = parserFor<
  components["schemas"]["ConnectionList"]
>()(z.object({ connections: z.array(ConnectionParser) }));

/** The apps this deployment lets the organization connect. */
export async function listConnectionProviders(
  org: string,
): Promise<RefusableRead<ConnectionProvider[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/connection-providers`,
      ConnectionProviderListParser,
    ),
  );
  return read.status === "ok"
    ? { status: "ok", data: read.data.providers }
    : read;
}

/** The apps the organization connected, by name. */
export async function listConnections(
  org: string,
): Promise<RefusableRead<Connection[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/connections`,
      ConnectionListParser,
    ),
  );
  return read.status === "ok"
    ? { status: "ok", data: read.data.connections }
    : read;
}
