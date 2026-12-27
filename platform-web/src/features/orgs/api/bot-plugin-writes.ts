"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";

import { botRefusal } from "./bot-refusal";
import {
  BotPluginsParser,
  PluginVersionListParser,
  type BotPlugins,
  type BotPluginWrite,
  type PluginVersionList,
} from "./bot-plugins";
import { orgPath } from "./orgs";

/** What a plugin write answered: the plugins as declared, or a refusal. */
export type BotPluginsWriteResult =
  | { status: "saved"; plugins: BotPlugins }
  | { status: "error"; message: string };

/** What a version read answered: the versions, or a refusal. */
export type PluginVersionsResult =
  | { status: "ok"; versions: PluginVersionList }
  | { status: "error"; message: string };

/** What a restart answered: asked, or a refusal. */
export type RestartResult =
  { status: "asked" } | { status: "error"; message: string };

const BotSchema = z.object({ org: z.string().min(1), bot: z.string().min(1) });

const WriteSchema = z.array(
  z.object({
    reference: z.string().trim().min(1).max(512),
    version: z.string().max(128).optional(),
    options: z.record(z.string(), z.string()).optional(),
    enabled: z.boolean(),
  }),
);

/**
 * Reads one plugin repository's versions, for the install dialog. A
 * reference a person typed is taken only where it is a repository of
 * built plugins; garam answers anything else 422.
 */
export async function readPluginVersions(
  org: string,
  reference: string,
): Promise<PluginVersionsResult> {
  if (org === "" || reference.trim() === "") {
    return { status: "error", message: "Name a plugin's OCI reference." };
  }
  try {
    const versions = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/plugin-versions?reference=${encodeURIComponent(reference.trim())}`,
      PluginVersionListParser,
    );
    return { status: "ok", versions };
  } catch (error) {
    return refusal(error);
  }
}

/**
 * Sets a bot's plugins: garam resolves each tag to its digest and
 * writes the bot's next generation (garam-bot ADR 0098).
 */
export async function putBotPlugins(
  org: string,
  bot: string,
  plugins: BotPluginWrite[],
): Promise<BotPluginsWriteResult> {
  const target = BotSchema.safeParse({ org, bot });
  const list = WriteSchema.safeParse(plugins);
  if (!target.success || !list.success) {
    return { status: "error", message: "Each plugin needs an OCI reference." };
  }
  try {
    const saved = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}/plugins`,
      BotPluginsParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ plugins: list.data }),
      },
    );
    revalidatePath(`/console/orgs/${org}/agents/${bot}`);
    return { status: "saved", plugins: saved };
  } catch (error) {
    return botRefusal(error);
  }
}

/**
 * Asks that a bot's workspaces restart, keeping their disks, so a
 * plugin that waits for it is applied (PLUG-3). One call, one request.
 */
export async function restartBotWorkspaces(
  org: string,
  bot: string,
): Promise<RestartResult> {
  if (!BotSchema.safeParse({ org, bot }).success) {
    return { status: "error", message: "Name the bot to restart." };
  }
  try {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/bots/${encodeURIComponent(bot)}/restart`,
      z.unknown(),
      { method: "POST" },
    );
  } catch (error) {
    return botRefusal(error);
  }
  revalidatePath(`/console/orgs/${org}/agents/${bot}`);
  return { status: "asked" };
}
