import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetchAuthenticated,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath } from "./orgs";

/** A plugin the bot settings offer: garam's or the organization's. */
export type PluginCatalogEntry = components["schemas"]["PluginCatalogEntry"];
/** One tag of a plugin's repository. */
export type PluginVersion = components["schemas"]["PluginVersion"];
/** A repository's versions, and whether they are the last read kept. */
export type PluginVersionList = components["schemas"]["PluginVersionList"];
/** A bot's declared plugins, with their states in its workspaces. */
export type BotPlugins = components["schemas"]["BotPlugins"];
/** One plugin a bot declares. */
export type BotPlugin = components["schemas"]["BotPlugin"];
/** One plugin to declare. */
export type BotPluginWrite = components["schemas"]["BotPluginWrite"];

const CatalogEntryParser = parserFor<PluginCatalogEntry>()(
  z.object({
    id: z.string(),
    repository: z.string(),
    source: z.enum(["garam", "organization"]),
    baked: z.boolean(),
    description: z.record(z.string(), z.string()).optional(),
  }),
);

const CatalogParser = parserFor<components["schemas"]["PluginCatalog"]>()(
  z.object({ plugins: z.array(CatalogEntryParser) }),
);

const VersionParser = parserFor<PluginVersion>()(
  z.object({
    tag: z.string(),
    digest: z.string(),
    name: z.string(),
    version: z.string(),
    stable: z.boolean(),
    needsRestart: z.boolean(),
    options: z.record(z.string(), z.unknown()).optional(),
  }),
);

export const PluginVersionListParser = parserFor<PluginVersionList>()(
  z.object({
    repository: z.string(),
    versions: z.array(VersionParser),
    readAt: z.string(),
    stale: z.boolean(),
  }),
);

const StateParser = parserFor<components["schemas"]["BotPluginState"]>()(
  z.object({
    attachment: z.string(),
    state: z.string(),
    digest: z.string().optional(),
    reason: z.string().optional(),
    message: z.string().optional(),
    since: z.string().optional(),
  }),
);

export const BotPluginsParser = parserFor<BotPlugins>()(
  z.object({
    plugins: z.array(
      z.object({
        name: z.string(),
        ref: z.string(),
        repository: z.string(),
        version: z.string(),
        options: z.record(z.string(), z.string()).optional(),
        enabled: z.boolean(),
        states: z.array(StateParser),
      }),
    ),
    workspaceRestart: z.string().optional(),
    workspaceRestartObserved: z.string().optional(),
    restartRequired: z.boolean(),
    pluginsSupported: z.boolean(),
    pluginsUnsupportedReason: z.string().optional(),
  }),
);

/**
 * What a read of a bot's plugins answered: the plugins, none where the
 * bot is not one an organization declares on a cluster (a personal bot,
 * or one garam holds no declaration of), refused, or unreachable.
 */
export type BotPluginsRead =
  | { status: "ok"; data: BotPlugins; catalog: PluginCatalogEntry[] }
  | { status: "none" }
  | { status: "forbidden" }
  | { status: "unreachable" };

/**
 * A bot's plugins with the list the settings offer (garam#3002,
 * garam#3003). A bot with no declaration answers none rather than
 * not-found: the page around it is still the bot's.
 */
export async function readBotPlugins(
  org: string,
  bot: string,
): Promise<BotPluginsRead> {
  try {
    const [data, catalog] = await Promise.all([
      garamFetchAuthenticated(
        `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}/plugins`,
        BotPluginsParser,
      ),
      garamFetchAuthenticated(`/orgs/${orgPath(org)}/plugins`, CatalogParser),
    ]);
    return { status: "ok", data, catalog: catalog.plugins };
  } catch (error) {
    if (error instanceof GaramUnreachableError)
      return { status: "unreachable" };
    if (error instanceof GaramApiError) {
      if (error.status === 403) return { status: "forbidden" };
      // 404: no declaration; 503: plugins or availability not configured.
      if (error.status === 404 || error.status === 503)
        return { status: "none" };
    }
    throw error;
  }
}
