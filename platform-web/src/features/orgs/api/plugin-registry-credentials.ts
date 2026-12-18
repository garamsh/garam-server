import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * A registry the organization's plugins are read from, and whether it
 * set a credential for it (garam-server ADR 0335). The credential itself
 * is never answered, sealed or not.
 */
export type PluginRegistryCredential =
  components["schemas"]["PluginRegistryCredential"];

export const PluginRegistryCredentialParser =
  parserFor<PluginRegistryCredential>()(
    z.object({ host: z.string(), set: z.boolean() }),
  );

const PluginRegistryCredentialListParser = parserFor<
  components["schemas"]["PluginRegistryCredentialList"]
>()(z.object({ credentials: z.array(PluginRegistryCredentialParser) }));

/** The registries the organization's plugins are read from, by host. */
export async function listPluginRegistryCredentials(
  org: string,
): Promise<RefusableRead<PluginRegistryCredential[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/plugin-registry-credentials`,
      PluginRegistryCredentialListParser,
    ),
  );
  return read.status === "ok"
    ? { status: "ok", data: read.data.credentials }
    : read;
}
