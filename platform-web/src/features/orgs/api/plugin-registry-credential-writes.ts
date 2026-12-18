"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath } from "./orgs";
import { PluginRegistryCredentialParser } from "./plugin-registry-credentials";

/**
 * What a registry credential form has to show: nothing yet, a form
 * filled short of what the API takes, a refusal, or the host garam
 * sealed a credential for. What was typed is never shown again.
 */
export type PutPluginRegistryCredentialState =
  | { status: "idle" }
  | { status: "invalid" }
  | { status: "error"; message: string }
  | { status: "saved"; host: string };

// A registry's host, with its port where it has one: what an OCI
// reference names before its first slash.
const HOST = /^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$/;

const PutSchema = z.object({
  org: z.string().min(1),
  host: z.string().trim().toLowerCase().regex(HOST).max(253),
  username: z.string().min(1).max(256),
  password: z.string().min(1).max(8192),
});

/**
 * Sets or replaces the credential the organization's plugins are read
 * with from one registry. garam seals it at once and answers only the
 * host (garam-server ADR 0335); the values go no further than this
 * request.
 */
export async function putPluginRegistryCredential(
  _state: PutPluginRegistryCredentialState,
  formData: FormData,
): Promise<PutPluginRegistryCredentialState> {
  const parsed = PutSchema.safeParse({
    org: formData.get("org"),
    host: formData.get("host"),
    username: formData.get("username"),
    password: formData.get("password"),
  });
  if (!parsed.success) return { status: "invalid" };
  const { org, host, username, password } = parsed.data;
  let saved: string;
  try {
    ({ host: saved } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/plugin-registry-credentials/${encodeURIComponent(host)}`,
      PluginRegistryCredentialParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          username,
          password,
        } satisfies components["schemas"]["PluginRegistryCredentialWrite"]),
      },
    ));
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/settings`);
  return { status: "saved", host: saved };
}

/** What a remove control has to show: nothing yet, or a refusal. */
export type DeletePluginRegistryCredentialState =
  { status: "idle" } | { status: "error"; message: string };

const DeleteSchema = z.object({
  org: z.string().min(1),
  host: z.string().min(1),
});

/**
 * Removes the credential of one registry; its plugins are read
 * anonymously from the next read on.
 */
export async function deletePluginRegistryCredential(
  _state: DeletePluginRegistryCredentialState,
  formData: FormData,
): Promise<DeletePluginRegistryCredentialState> {
  const parsed = DeleteSchema.safeParse({
    org: formData.get("org"),
    host: formData.get("host"),
  });
  if (!parsed.success) return { status: "idle" };
  const { org, host } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/plugin-registry-credentials/${encodeURIComponent(host)}`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/settings`);
  return { status: "idle" };
}
